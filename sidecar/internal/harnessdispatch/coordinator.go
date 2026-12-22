package harnessdispatch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
)

type exitInfo struct {
	status   string
	exitCode *int
}

type Coordinator struct {
	host           Host
	dataDir        string
	policyMode     string
	permissionMode string
	now            func() time.Time
	pendingTTL     time.Duration
	detectTTL      time.Duration

	opMu sync.Mutex
	mu   sync.Mutex

	state      persistedState
	pending    *Pending
	activeTurn *activeTurn

	catalog    []agenthost.HarnessSummary
	catalogAt  time.Time
	detections []agenthost.HarnessDetection
	detectAt   time.Time

	recentNative map[string]string
	recentExit   map[string]exitInfo

	emitChoice func(ChoiceEvent)
	emitStatus func(StatusEvent)
}

func New(options Options) *Coordinator {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	pendingTTL := options.PendingTTL
	if pendingTTL <= 0 {
		pendingTTL = defaultPendingTTL
	}
	detectTTL := options.DetectTTL
	if detectTTL <= 0 {
		detectTTL = defaultDetectTTL
	}
	permissionMode := strings.TrimSpace(options.PermissionMode)
	if permissionMode == "" {
		permissionMode = "workspace_write"
	}
	c := &Coordinator{
		host:           options.Host,
		dataDir:        strings.TrimSpace(options.DataDir),
		policyMode:     strings.TrimSpace(options.PolicyMode),
		permissionMode: permissionMode,
		now:            now,
		pendingTTL:     pendingTTL,
		detectTTL:      detectTTL,
		emitChoice:     options.EmitChoice,
		emitStatus:     options.EmitStatus,
		recentNative:   make(map[string]string),
		recentExit:     make(map[string]exitInfo),
	}
	c.loadState()
	return c
}

func (c *Coordinator) SetEmitters(choice func(ChoiceEvent), status func(StatusEvent)) {
	c.mu.Lock()
	c.emitChoice = choice
	c.emitStatus = status
	c.mu.Unlock()
}

func (c *Coordinator) loadState() {
	c.state.Sessions = make(map[string]SessionRecord)
	if c.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(c.dataDir, stateFileName))
	if err != nil {
		return
	}
	var loaded persistedState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if loaded.Sessions == nil {
		loaded.Sessions = make(map[string]SessionRecord)
	}
	c.state = loaded
}

func (c *Coordinator) saveLocked() {
	if c.dataDir == "" {
		return
	}
	data, err := json.MarshalIndent(c.state, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(c.dataDir, 0o700)
	path := filepath.Join(c.dataDir, stateFileName)
	temp := fmt.Sprintf("%s.tmp-%d-%s", path, os.Getpid(), randomHex(3))
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
	}
}

func (c *Coordinator) Close() error {
	if idle, ok := c.host.(interface {
		ShutdownIfIdle(context.Context) (agenthost.ShutdownIfIdlePayload, error)
	}); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = idle.ShutdownIfIdle(ctx)
		cancel()
	}
	if closer, ok := c.host.(interface{ Close() error }); ok {
		return closer.Close()
	}
	return nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(buf)
}

func newSessionID() string {
	return "ses_" + randomHex(10)
}

func sessionKey(workspaceID, harnessID string) string {
	return workspaceID + "|" + harnessID
}

func nowMillis(t time.Time) int64 {
	return t.UnixMilli()
}

func workspaceOption(ws Workspace) WorkspaceOption {
	return WorkspaceOption{ID: ws.ID, Name: ws.Name}
}

func copyWorkspace(ws Workspace) Workspace {
	return ws
}

func findWorkspaceByID(workspaces []Workspace, id string) *Workspace {
	for i := range workspaces {
		if workspaces[i].ID == id {
			copied := workspaces[i]
			return &copied
		}
	}
	return nil
}

func findWorkspaceByQuery(workspaces []Workspace, query string) *Workspace {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	for i := range workspaces {
		if workspaces[i].ID == query {
			copied := workspaces[i]
			return &copied
		}
	}
	var matches []Workspace
	for _, ws := range workspaces {
		if strings.EqualFold(ws.Name, query) {
			matches = append(matches, ws)
		}
	}
	if len(matches) == 1 {
		copied := matches[0]
		return &copied
	}
	return nil
}

func (c *Coordinator) workspaceByIDLocked(id string) *Workspace {
	return findWorkspaceByID(c.state.Workspaces, id)
}

func (c *Coordinator) workspaceMatchLocked(query string) *Workspace {
	return findWorkspaceByQuery(c.state.Workspaces, query)
}

func pathEqual(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func workspaceIDForPath(path string) string {
	sum := sha256.Sum256([]byte(path))
	return "ws_" + hex.EncodeToString(sum[:6])
}

func uniqueWorkspaceNameLocked(workspaces []Workspace, base, parent string) string {
	name := base
	if name == "" {
		name = "project"
	}
	taken := func(candidate string) bool {
		for _, ws := range workspaces {
			if strings.EqualFold(ws.Name, candidate) {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	if parent != "" {
		candidate := fmt.Sprintf("%s (%s)", base, parent)
		if !taken(candidate) {
			return candidate
		}
	}
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)", base, i)
		if !taken(candidate) {
			return candidate
		}
	}
	return fmt.Sprintf("%s %s", base, randomHex(2))
}

func (c *Coordinator) addWorkspaceLocked(rawPath string) (Workspace, error) {
	path := strings.TrimSpace(rawPath)
	if path == "" {
		return Workspace{}, errors.New("workspace path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return Workspace{}, fmt.Errorf("resolve workspace path: %w", err)
	}
	absolute = filepath.Clean(absolute)
	info, err := os.Stat(absolute)
	if err != nil {
		return Workspace{}, fmt.Errorf("workspace does not exist: %s", absolute)
	}
	if !info.IsDir() {
		return Workspace{}, fmt.Errorf("workspace is not a directory: %s", absolute)
	}
	if evaluated, err := filepath.EvalSymlinks(absolute); err == nil && evaluated != "" {
		absolute = filepath.Clean(evaluated)
	}
	for i := range c.state.Workspaces {
		if pathEqual(c.state.Workspaces[i].Path, absolute) {
			c.state.Workspaces[i].LastUsedAt = nowMillis(c.now())
			ws := c.state.Workspaces[i]
			c.saveLocked()
			return ws, nil
		}
	}
	base := filepath.Base(absolute)
	parent := filepath.Base(filepath.Dir(absolute))
	if parent == base {
		parent = ""
	}
	ws := Workspace{
		ID:         workspaceIDForPath(absolute),
		Name:       uniqueWorkspaceNameLocked(c.state.Workspaces, base, parent),
		Path:       absolute,
		LastUsedAt: nowMillis(c.now()),
	}
	for attempt := 0; attempt < 10; attempt++ {
		collision := false
		for _, existing := range c.state.Workspaces {
			if existing.ID == ws.ID {
				collision = true
				break
			}
		}
		if !collision {
			break
		}
		ws.ID = "ws_" + randomHex(6)
	}
	c.state.Workspaces = append(c.state.Workspaces, ws)
	c.saveLocked()
	return ws, nil
}

func (c *Coordinator) workspaceCandidatesLocked(explicit *Workspace) []WorkspaceOption {
	ordered := make([]Workspace, 0, len(c.state.Workspaces))
	if explicit != nil {
		ordered = append(ordered, *explicit)
	}
	if c.state.Active != nil {
		if active := c.workspaceByIDLocked(c.state.Active.WorkspaceID); active != nil {
			ordered = append(ordered, *active)
		}
	}
	rest := make([]Workspace, 0, len(c.state.Workspaces))
	rest = append(rest, c.state.Workspaces...)
	sort.SliceStable(rest, func(i, j int) bool {
		return rest[i].LastUsedAt > rest[j].LastUsedAt
	})
	ordered = append(ordered, rest...)
	seen := make(map[string]bool, len(ordered))
	out := make([]WorkspaceOption, 0, maxWorkspaceCandidates)
	for _, ws := range ordered {
		if seen[ws.ID] {
			continue
		}
		seen[ws.ID] = true
		out = append(out, workspaceOption(ws))
		if len(out) >= maxWorkspaceCandidates {
			break
		}
	}
	return out
}

func (c *Coordinator) catalogFor(ctx context.Context, refresh bool) ([]agenthost.HarnessSummary, error) {
	if c.host == nil {
		return nil, errors.New("Agent Host is not configured")
	}
	c.mu.Lock()
	if !refresh && len(c.catalog) > 0 && c.now().Sub(c.catalogAt) < c.detectTTL {
		out := append([]agenthost.HarnessSummary(nil), c.catalog...)
		c.mu.Unlock()
		return out, nil
	}
	c.mu.Unlock()
	list, err := c.host.ListHarnesses(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.catalog = append([]agenthost.HarnessSummary(nil), list...)
	c.catalogAt = c.now()
	c.mu.Unlock()
	return list, nil
}

func (c *Coordinator) detectionsFor(ctx context.Context, refresh bool) ([]agenthost.HarnessDetection, error) {
	if c.host == nil {
		return nil, errors.New("Agent Host is not configured")
	}
	c.mu.Lock()
	if !refresh && len(c.detections) > 0 && c.now().Sub(c.detectAt) < c.detectTTL {
		out := append([]agenthost.HarnessDetection(nil), c.detections...)
		c.mu.Unlock()
		return out, nil
	}
	c.mu.Unlock()
	results, err := c.host.DetectHarnesses(ctx, "")
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.detections = append([]agenthost.HarnessDetection(nil), results...)
	c.detectAt = c.now()
	c.mu.Unlock()
	return results, nil
}

func harnessOptions(catalog []agenthost.HarnessSummary, detections []agenthost.HarnessDetection) ([]HarnessOption, []agenthost.HarnessSummary) {
	byID := make(map[string]agenthost.HarnessDetection, len(detections))
	for _, det := range detections {
		byID[det.Harness] = det
	}
	options := make([]HarnessOption, 0, len(catalog))
	available := make([]agenthost.HarnessSummary, 0, len(catalog))
	for _, summary := range catalog {
		det, ok := byID[summary.ID]
		option := HarnessOption{ID: summary.ID, Label: summary.Label, Available: ok && det.Status == "available"}
		if ok {
			option.Reason = det.Reason
			option.Detail = det.Detail
		} else {
			option.Reason = "not_checked"
		}
		options = append(options, option)
		if option.Available {
			available = append(available, summary)
		}
	}
	return options, available
}

func (c *Coordinator) harnessLabelLocked(id string) string {
	for _, summary := range c.catalog {
		if summary.ID == id {
			return summary.Label
		}
	}
	return id
}

func (c *Coordinator) catalogSummary(ctx context.Context, id string) (*agenthost.HarnessSummary, error) {
	// Reuse the cached catalog; startTurn is the only caller and the cache is
	// populated by Dispatch/Resolve before a start.
	c.mu.Lock()
	for i := range c.catalog {
		if c.catalog[i].ID == id {
			summary := c.catalog[i]
			c.mu.Unlock()
			return &summary, nil
		}
	}
	c.mu.Unlock()
	list, err := c.catalogFor(ctx, false)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			summary := list[i]
			return &summary, nil
		}
	}
	return nil, fmt.Errorf("unknown harness %q", id)
}

func (c *Coordinator) ensureHarnessAvailable(ctx context.Context, id string) (*agenthost.HarnessSummary, error) {
	summary, err := c.catalogSummary(ctx, id)
	if err != nil {
		return nil, err
	}
	detections, err := c.detectionsFor(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, det := range detections {
		if det.Harness != id {
			continue
		}
		if det.Status != "available" {
			reason := det.Reason
			if det.Detail != "" {
				if reason != "" {
					reason += ": " + det.Detail
				} else {
					reason = det.Detail
				}
			}
			if reason == "" {
				reason = det.Status
			}
			return nil, fmt.Errorf("%s is unavailable (%s)", summary.Label, reason)
		}
		return summary, nil
	}
	return nil, fmt.Errorf("%s is unavailable", summary.Label)
}

func choosePermissionMode(summary agenthost.HarnessSummary, desired string) (string, error) {
	allowed := summary.Capabilities.PermissionModes
	has := func(mode string) bool {
		for _, candidate := range allowed {
			if candidate == mode {
				return true
			}
		}
		return false
	}
	if desired == "unattended" {
		return "", fmt.Errorf("%s cannot be started in unattended mode from voice", summary.Label)
	}
	if has(desired) {
		return desired, nil
	}
	if has("read_only") {
		return "read_only", nil
	}
	if len(allowed) > 0 {
		if has("workspace_write") {
			return "workspace_write", nil
		}
	}
	return "", fmt.Errorf("%s has no supported safe permission mode", summary.Label)
}

func (c *Coordinator) emitChoiceEvent(event ChoiceEvent) {
	c.mu.Lock()
	emit := c.emitChoice
	c.mu.Unlock()
	if emit != nil {
		emit(event)
	}
}

func (c *Coordinator) emitStatusEvent(event StatusEvent) {
	c.mu.Lock()
	emit := c.emitStatus
	c.mu.Unlock()
	if emit != nil {
		emit(event)
	}
}

func (c *Coordinator) expirePendingLocked() *Pending {
	if c.pending != nil && nowMillis(c.now()) >= c.pending.ExpiresAt {
		expired := c.pending
		c.pending = nil
		return expired
	}
	return nil
}

func cloneVisualContext(in *VisualContext) *VisualContext {
	if in == nil {
		return nil
	}
	copied := *in
	if len(in.Elements) > 0 {
		elements := in.Elements
		if len(elements) > 12 {
			elements = elements[:12]
		}
		copied.Elements = append([]ContextElement(nil), elements...)
	}
	return &copied
}

func truncateRunes(value string, max int) string {
	if max <= 0 || utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}

func pendingToEvent(p *Pending) ChoiceEvent {
	return ChoiceEvent{
		Status:             p.Status,
		PendingID:          p.ID,
		Question:           p.Question,
		OriginalText:       p.OriginalText,
		FinalPrompt:        p.Prompt,
		VisualContext:      cloneVisualContext(p.VisualContext),
		DefaultWorkspaceID: p.DefaultWorkspaceID,
		DefaultHarness:     p.DefaultHarness,
		Workspaces:         append([]WorkspaceOption(nil), p.Workspaces...),
		Harnesses:          append([]HarnessOption(nil), p.Harnesses...),
	}
}

func cancelledEvent(p *Pending) ChoiceEvent {
	event := pendingToEvent(p)
	event.Status = "cancelled"
	return event
}

func (c *Coordinator) Dispatch(ctx context.Context, in DispatchInput) (DispatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return DispatchResult{}, errors.New("prompt is required")
	}
	if utf8.RuneCountInString(prompt) > maxPromptRunes {
		return DispatchResult{}, fmt.Errorf("prompt is too long (max %d characters)", maxPromptRunes)
	}
	originalText := truncateRunes(strings.TrimSpace(in.OriginalText), 2000)
	visualContext := cloneVisualContext(in.VisualContext)
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.host == nil {
		return DispatchResult{}, errors.New("Agent Host is not configured")
	}
	if c.policyMode == "dry-run" {
		return DispatchResult{}, errors.New("policy is dry-run; harness dispatch is disabled")
	}
	catalog, err := c.catalogFor(ctx, false)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("list coding harnesses: %w", err)
	}
	detections, err := c.detectionsFor(ctx, false)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("detect coding harnesses: %w", err)
	}
	harnessOpts, available := harnessOptions(catalog, detections)
	if len(available) == 0 {
		return DispatchResult{}, errors.New("no coding harness is available; install or sign in to one of the configured harnesses")
	}
	availableByID := make(map[string]agenthost.HarnessSummary, len(available))
	for _, summary := range available {
		availableByID[summary.ID] = summary
	}

	var explicitHarness string
	if query := strings.TrimSpace(in.Harness); query != "" {
		for _, summary := range catalog {
			if !strings.EqualFold(summary.ID, query) && !strings.EqualFold(summary.Label, query) {
				continue
			}
			if _, ok := availableByID[summary.ID]; !ok {
				return DispatchResult{}, fmt.Errorf("%s is not available on this machine", summary.Label)
			}
			explicitHarness = summary.ID
			break
		}
		if explicitHarness == "" {
			names := make([]string, 0, len(available))
			for _, summary := range available {
				names = append(names, summary.Label)
			}
			return DispatchResult{}, fmt.Errorf("unknown harness %q; available: %s", query, strings.Join(names, ", "))
		}
	}

	var oldPending *Pending
	var activeWS *Workspace
	var explicitWS *Workspace
	var unknownWorkspace string
	activeHarness := ""
	c.mu.Lock()
	if expired := c.expirePendingLocked(); expired != nil {
		oldPending = expired
	}
	if c.pending != nil {
		if oldPending == nil {
			oldPending = c.pending
		}
		c.pending = nil
	}
	if c.state.Active != nil {
		activeWS = c.workspaceByIDLocked(c.state.Active.WorkspaceID)
		activeHarness = c.state.Active.Harness
	}
	if query := strings.TrimSpace(in.Workspace); query != "" {
		if ws := c.workspaceMatchLocked(query); ws != nil {
			copied := copyWorkspace(*ws)
			explicitWS = &copied
		} else {
			unknownWorkspace = query
		}
	}
	c.mu.Unlock()
	if oldPending != nil {
		c.emitChoiceEvent(cancelledEvent(oldPending))
	}

	// Direct start only when the target is already pinned or the user
	// explicitly named the missing part and there is no ambiguity left.
	var targetWS *Workspace
	targetHarness := ""
	direct := false
	if unknownWorkspace == "" {
		switch {
		case explicitWS != nil:
			if explicitHarness != "" {
				targetWS, targetHarness, direct = explicitWS, explicitHarness, true
			} else if _, ok := availableByID[activeHarness]; ok && activeHarness != "" {
				targetWS, targetHarness, direct = explicitWS, activeHarness, true
			} else if len(available) == 1 {
				targetWS, targetHarness, direct = explicitWS, available[0].ID, true
			}
		case explicitHarness != "":
			if activeWS != nil {
				targetWS, targetHarness, direct = activeWS, explicitHarness, true
			}
		default:
			if activeWS != nil && activeHarness != "" {
				if _, ok := availableByID[activeHarness]; ok {
					targetWS, targetHarness, direct = activeWS, activeHarness, true
				}
			}
		}
	}
	if !in.RequireConfirmation && direct && targetWS != nil && targetHarness != "" {
		return c.startTurn(ctx, *targetWS, targetHarness, prompt, in.NewSession)
	}

	// Build a binding proposal for voice confirmation / visual chips.
	c.mu.Lock()
	workspaceCandidates := c.workspaceCandidatesLocked(explicitWS)
	defaultWorkspaceID := ""
	if explicitWS != nil {
		defaultWorkspaceID = explicitWS.ID
	} else if len(workspaceCandidates) > 0 {
		defaultWorkspaceID = workspaceCandidates[0].ID
	}
	defaultHarness := explicitHarness
	if defaultHarness == "" {
		if _, ok := availableByID[activeHarness]; ok && activeHarness != "" {
			defaultHarness = activeHarness
		} else if ws := c.workspaceByIDLocked(defaultWorkspaceID); ws != nil && ws.LastHarness != "" {
			if _, ok := availableByID[ws.LastHarness]; ok {
				defaultHarness = ws.LastHarness
			}
		}
	}
	if defaultHarness == "" {
		defaultHarness = available[0].ID
	}
	label := c.harnessLabelLocked(defaultHarness)
	status := "pending"
	requiresFolder := false
	var question string
	if defaultWorkspaceID == "" {
		status = "needs_folder"
		requiresFolder = true
		question = fmt.Sprintf("Choose a project folder to start %s.", label)
	} else if ws := c.workspaceByIDLocked(defaultWorkspaceID); ws != nil {
		if unknownWorkspace != "" {
			question = fmt.Sprintf("I could not find a project named %q. Use %q with %s?", unknownWorkspace, ws.Name, label)
		} else {
			question = fmt.Sprintf("Use %q with %s?", ws.Name, label)
		}
	}
	nowMs := nowMillis(c.now())
	pending := &Pending{
		ID:                 "choice_" + randomHex(7),
		Prompt:             prompt,
		OriginalText:       originalText,
		VisualContext:      visualContext,
		Status:             status,
		Question:           question,
		DefaultWorkspaceID: defaultWorkspaceID,
		DefaultHarness:     defaultHarness,
		Workspaces:         workspaceCandidates,
		Harnesses:          harnessOpts,
		CreatedAt:          nowMs,
		ExpiresAt:          nowMs + c.pendingTTL.Milliseconds(),
		UserTurn:           in.UserTurn,
	}
	c.pending = pending
	c.mu.Unlock()

	c.emitChoiceEvent(pendingToEvent(pending))
	return DispatchResult{
		Status:             "needs_choice",
		PendingID:          pending.ID,
		Question:           pending.Question,
		DefaultWorkspaceID: pending.DefaultWorkspaceID,
		DefaultHarness:     pending.DefaultHarness,
		Workspaces:         append([]WorkspaceOption(nil), pending.Workspaces...),
		Harnesses:          append([]HarnessOption(nil), pending.Harnesses...),
		RequiresFolder:     requiresFolder,
		Message:            pending.Question,
	}, nil
}

func (c *Coordinator) ResolveChoice(ctx context.Context, in ResolveInput) (DispatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.host == nil {
		return DispatchResult{}, errors.New("Agent Host is not configured")
	}
	pendingID := strings.TrimSpace(in.PendingID)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if pendingID == "" || action == "" {
		return DispatchResult{}, errors.New("pending_id and action are required")
	}
	if c.policyMode == "dry-run" {
		return DispatchResult{}, errors.New("policy is dry-run; harness dispatch is disabled")
	}
	promptOverride := ""
	if rawPrompt := strings.TrimSpace(in.Prompt); rawPrompt != "" {
		if !in.TrustedUI {
			return DispatchResult{}, errors.New("final prompt editing is only allowed from the trusted desktop UI")
		}
		if utf8.RuneCountInString(rawPrompt) > maxPromptRunes {
			return DispatchResult{}, fmt.Errorf("prompt is too long (max %d characters)", maxPromptRunes)
		}
		promptOverride = rawPrompt
	}

	var expired *Pending
	c.mu.Lock()
	if exp := c.expirePendingLocked(); exp != nil {
		expired = exp
	}
	if expired != nil {
		c.mu.Unlock()
		c.emitChoiceEvent(cancelledEvent(expired))
		return DispatchResult{}, errors.New("the target choice expired; ask again")
	}
	if c.pending == nil || c.pending.ID != pendingID {
		c.mu.Unlock()
		return DispatchResult{}, errors.New("that target choice is no longer pending")
	}
	pending := *c.pending
	pending.Workspaces = append([]WorkspaceOption(nil), c.pending.Workspaces...)
	pending.Harnesses = append([]HarnessOption(nil), c.pending.Harnesses...)
	pending.VisualContext = cloneVisualContext(c.pending.VisualContext)
	if promptOverride != "" && action != "cancel" {
		pending.Prompt = promptOverride
		c.pending.Prompt = promptOverride
	}
	c.mu.Unlock()
	if !in.TrustedUI && pending.UserTurn > 0 && action != "cancel" && action != "choose_folder" && in.UserTurn <= pending.UserTurn {
		return DispatchResult{}, errors.New("an explicit user confirmation is required before starting a coding task")
	}

	cancelPending := func() {
		c.mu.Lock()
		if c.pending != nil && c.pending.ID == pendingID {
			c.pending = nil
		}
		c.mu.Unlock()
	}

	switch action {
	case "cancel":
		cancelPending()
		event := pendingToEvent(&pending)
		event.Status = "cancelled"
		c.emitChoiceEvent(event)
		return DispatchResult{Status: "cancelled", PendingID: pendingID, Message: "Cancelled."}, nil

	case "choose_folder":
		c.mu.Lock()
		if c.pending != nil && c.pending.ID == pendingID {
			c.pending.Status = "needs_folder"
			pending = *c.pending
			pending.Workspaces = append([]WorkspaceOption(nil), c.pending.Workspaces...)
			pending.Harnesses = append([]HarnessOption(nil), c.pending.Harnesses...)
		}
		c.mu.Unlock()
		event := pendingToEvent(&pending)
		event.Status = "needs_folder"
		c.emitChoiceEvent(event)
		return DispatchResult{
			Status:             "needs_choice",
			PendingID:          pending.ID,
			Question:           pending.Question,
			DefaultWorkspaceID: pending.DefaultWorkspaceID,
			DefaultHarness:     pending.DefaultHarness,
			Workspaces:         append([]WorkspaceOption(nil), pending.Workspaces...),
			Harnesses:          append([]HarnessOption(nil), pending.Harnesses...),
			RequiresFolder:     true,
			Message:            "Choose a project folder.",
		}, nil

	case "select_folder":
		path := strings.TrimSpace(in.Path)
		if path == "" {
			return DispatchResult{}, errors.New("path is required when selecting a folder")
		}
		c.mu.Lock()
		ws, err := c.addWorkspaceLocked(path)
		c.mu.Unlock()
		if err != nil {
			return DispatchResult{}, err
		}
		harnessID := pending.DefaultHarness
		if harnessID == "" {
			catalog, err := c.catalogFor(ctx, false)
			if err != nil {
				return DispatchResult{}, err
			}
			detections, err := c.detectionsFor(ctx, false)
			if err != nil {
				return DispatchResult{}, err
			}
			_, available := harnessOptions(catalog, detections)
			if len(available) == 0 {
				return DispatchResult{}, errors.New("no coding harness is available")
			}
			harnessID = available[0].ID
		}
		if _, err := c.ensureHarnessAvailable(ctx, harnessID); err != nil {
			return DispatchResult{}, err
		}
		cancelPending()
		result, err := c.startTurn(ctx, ws, harnessID, pending.Prompt, false)
		if err != nil {
			c.emitChoiceEvent(ChoiceEvent{Status: "error", PendingID: pendingID, Message: err.Error()})
			return DispatchResult{}, err
		}
		c.emitChoiceEvent(choiceResolvedEvent(pendingID, result))
		return result, nil

	case "confirm":
		wsID := strings.TrimSpace(in.WorkspaceID)
		if wsID == "" {
			wsID = pending.DefaultWorkspaceID
		}
		harnessID := strings.TrimSpace(in.Harness)
		if harnessID == "" {
			harnessID = pending.DefaultHarness
		}
		if wsID == "" {
			c.mu.Lock()
			if c.pending != nil && c.pending.ID == pendingID {
				c.pending.Status = "needs_folder"
				pending = *c.pending
			}
			c.mu.Unlock()
			event := pendingToEvent(&pending)
			event.Status = "needs_folder"
			c.emitChoiceEvent(event)
			return DispatchResult{
				Status:             "needs_choice",
				PendingID:          pending.ID,
				Question:           pending.Question,
				DefaultWorkspaceID: pending.DefaultWorkspaceID,
				DefaultHarness:     pending.DefaultHarness,
				Workspaces:         append([]WorkspaceOption(nil), pending.Workspaces...),
				Harnesses:          append([]HarnessOption(nil), pending.Harnesses...),
				RequiresFolder:     true,
				Message:            "Choose a project folder.",
			}, nil
		}
		return c.resolveToStart(ctx, pendingID, pending, wsID, harnessID, cancelPending, false)

	case "select":
		wsID := strings.TrimSpace(in.WorkspaceID)
		if wsID == "" {
			wsID = pending.DefaultWorkspaceID
		}
		harnessID := strings.TrimSpace(in.Harness)
		if harnessID == "" {
			harnessID = pending.DefaultHarness
		}
		if wsID == "" {
			c.mu.Lock()
			if c.pending != nil && c.pending.ID == pendingID {
				c.pending.Status = "needs_folder"
				pending = *c.pending
			}
			c.mu.Unlock()
			event := pendingToEvent(&pending)
			event.Status = "needs_folder"
			c.emitChoiceEvent(event)
			return DispatchResult{
				Status:             "needs_choice",
				PendingID:          pending.ID,
				Question:           pending.Question,
				DefaultWorkspaceID: pending.DefaultWorkspaceID,
				DefaultHarness:     pending.DefaultHarness,
				Workspaces:         append([]WorkspaceOption(nil), pending.Workspaces...),
				Harnesses:          append([]HarnessOption(nil), pending.Harnesses...),
				RequiresFolder:     true,
				Message:            "Choose a project folder.",
			}, nil
		}
		return c.resolveToStart(ctx, pendingID, pending, wsID, harnessID, cancelPending, true)

	default:
		return DispatchResult{}, fmt.Errorf("unknown choice action %q", action)
	}
}

func (c *Coordinator) resolveToStart(
	ctx context.Context,
	pendingID string,
	pending Pending,
	workspaceID string,
	harnessID string,
	cancelPending func(),
	validateCandidates bool,
) (DispatchResult, error) {
	c.mu.Lock()
	ws := c.workspaceByIDLocked(workspaceID)
	if validateCandidates && ws == nil {
		for _, option := range pending.Workspaces {
			if option.ID == workspaceID {
				ws = c.workspaceByIDLocked(workspaceID)
				break
			}
		}
	}
	if ws == nil {
		c.mu.Unlock()
		return DispatchResult{}, fmt.Errorf("unknown workspace %q", workspaceID)
	}
	wsCopy := copyWorkspace(*ws)
	c.mu.Unlock()

	if harnessID == "" {
		catalog, err := c.catalogFor(ctx, false)
		if err != nil {
			return DispatchResult{}, err
		}
		detections, err := c.detectionsFor(ctx, false)
		if err != nil {
			return DispatchResult{}, err
		}
		_, available := harnessOptions(catalog, detections)
		if len(available) == 0 {
			return DispatchResult{}, errors.New("no coding harness is available")
		}
		harnessID = available[0].ID
	}
	matchedHarness := ""
	catalog, err := c.catalogFor(ctx, false)
	if err != nil {
		return DispatchResult{}, err
	}
	for _, summary := range catalog {
		if strings.EqualFold(summary.ID, harnessID) || strings.EqualFold(summary.Label, harnessID) {
			matchedHarness = summary.ID
			break
		}
	}
	if matchedHarness == "" {
		return DispatchResult{}, fmt.Errorf("unknown harness %q", harnessID)
	}
	if _, err := c.ensureHarnessAvailable(ctx, matchedHarness); err != nil {
		return DispatchResult{}, err
	}

	cancelPending()
	result, err := c.startTurn(ctx, wsCopy, matchedHarness, pending.Prompt, false)
	if err != nil {
		c.emitChoiceEvent(ChoiceEvent{Status: "error", PendingID: pendingID, Message: err.Error()})
		return DispatchResult{}, err
	}
	c.emitChoiceEvent(choiceResolvedEvent(pendingID, result))
	return result, nil
}

func choiceResolvedEvent(pendingID string, result DispatchResult) ChoiceEvent {
	return ChoiceEvent{
		Status:        "resolved",
		PendingID:     pendingID,
		WorkspaceID:   result.WorkspaceID,
		WorkspaceName: result.WorkspaceName,
		Harness:       result.Harness,
		HarnessLabel:  result.HarnessLabel,
		SessionID:     result.SessionID,
		Message:       result.Message,
	}
}

func (c *Coordinator) startTurn(
	ctx context.Context,
	ws Workspace,
	harnessID string,
	prompt string,
	newSession bool,
) (DispatchResult, error) {
	summary, err := c.ensureHarnessAvailable(ctx, harnessID)
	if err != nil {
		return DispatchResult{}, err
	}
	mode, err := choosePermissionMode(*summary, c.permissionMode)
	if err != nil {
		return DispatchResult{}, err
	}

	c.mu.Lock()
	if c.activeTurn != nil && (c.activeTurn.Status == "starting" || c.activeTurn.Status == "live") {
		c.mu.Unlock()
		return DispatchResult{}, errors.New("a coding task is still running; stop it before starting another")
	}
	key := sessionKey(ws.ID, harnessID)
	record, hasRecord := c.state.Sessions[key]
	sessionID := ""
	resumeID := ""
	if !newSession && hasRecord && record.SessionID != "" {
		sessionID = record.SessionID
		resumeID = record.NativeSessionID
	} else {
		sessionID = newSessionID()
	}
	c.mu.Unlock()

	payload, err := c.host.CreateOrAttach(ctx, agenthost.CreateOrAttachParams{
		SessionID:       sessionID,
		Harness:         harnessID,
		Cwd:             ws.Path,
		Prompt:          prompt,
		ResumeSessionID: resumeID,
		PermissionMode:  mode,
	})
	if err != nil {
		return DispatchResult{}, fmt.Errorf("start %s: %w", summary.Label, err)
	}

	nowMs := nowMillis(c.now())
	native := ""
	if payload.NativeSessionID != nil {
		native = *payload.NativeSessionID
	}
	status := payload.Status
	if status == "" {
		status = "starting"
	}
	exitCode := payload.ExitCode
	errorText := ""
	if payload.Error != nil {
		errorText = *payload.Error
	}
	turnKey := payload.SessionID + "|" + payload.IncarnationID

	c.mu.Lock()
	record = c.state.Sessions[key]
	record.SessionID = payload.SessionID
	if native != "" {
		record.NativeSessionID = native
	}
	if cached, ok := c.recentNative[payload.SessionID]; ok && cached != "" {
		record.NativeSessionID = cached
		delete(c.recentNative, payload.SessionID)
	}
	c.state.Sessions[key] = record
	for i := range c.state.Workspaces {
		if c.state.Workspaces[i].ID == ws.ID {
			c.state.Workspaces[i].LastUsedAt = nowMs
			c.state.Workspaces[i].LastHarness = harnessID
			ws = c.state.Workspaces[i]
			break
		}
	}
	c.state.Active = &Binding{
		WorkspaceID: ws.ID,
		Harness:     harnessID,
		SessionID:   payload.SessionID,
	}
	turn := &activeTurn{
		SessionID:     payload.SessionID,
		IncarnationID: payload.IncarnationID,
		WorkspaceID:   ws.ID,
		Harness:       harnessID,
		Status:        status,
		ExitCode:      exitCode,
		Error:         errorText,
	}
	if recent, ok := c.recentExit[turnKey]; ok {
		turn.Status = recent.status
		turn.ExitCode = recent.exitCode
		delete(c.recentExit, turnKey)
	}
	c.activeTurn = turn
	label := c.harnessLabelLocked(harnessID)
	eventState := "running"
	if turn.Status != "starting" && turn.Status != "live" {
		eventState = turn.Status
	}
	statusEvent := StatusEvent{
		State:         eventState,
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Harness:       harnessID,
		HarnessLabel:  label,
		SessionID:     payload.SessionID,
		ExitCode:      turn.ExitCode,
		Error:         turn.Error,
	}
	c.saveLocked()
	c.mu.Unlock()
	c.emitStatusEvent(statusEvent)

	return DispatchResult{
		Status:        "started",
		Started:       true,
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Harness:       harnessID,
		HarnessLabel:  label,
		SessionID:     payload.SessionID,
		Message:       fmt.Sprintf("Started %s in %s.", label, ws.Name),
	}, nil
}

func (c *Coordinator) HandleHostEvent(event agenthost.Event) {
	if c == nil || event.SessionID == "" {
		return
	}
	var statusEvent *StatusEvent
	c.mu.Lock()
	switch event.Type {
	case "agent-event":
		if event.Payload != nil && event.Payload.Kind == "native_session" && event.Payload.NativeSessionID != "" {
			c.recentNative[event.SessionID] = event.Payload.NativeSessionID
			changed := false
			for key, record := range c.state.Sessions {
				if record.SessionID == event.SessionID && record.NativeSessionID != event.Payload.NativeSessionID {
					record.NativeSessionID = event.Payload.NativeSessionID
					c.state.Sessions[key] = record
					changed = true
				}
			}
			if changed {
				c.saveLocked()
			}
		}
	case "exit":
		key := event.SessionID + "|" + event.IncarnationID
		info := exitInfo{status: event.Status, exitCode: event.ExitCode}
		if len(c.recentExit) > 128 {
			c.recentExit = make(map[string]exitInfo)
		}
		c.recentExit[key] = info
		if c.activeTurn != nil &&
			c.activeTurn.SessionID == event.SessionID &&
			c.activeTurn.IncarnationID == event.IncarnationID {
			c.activeTurn.Status = event.Status
			c.activeTurn.ExitCode = event.ExitCode
			if ws := c.workspaceByIDLocked(c.activeTurn.WorkspaceID); ws != nil {
				statusEvent = &StatusEvent{
					State:         event.Status,
					WorkspaceID:   ws.ID,
					WorkspaceName: ws.Name,
					Harness:       c.activeTurn.Harness,
					HarnessLabel:  c.harnessLabelLocked(c.activeTurn.Harness),
					SessionID:     event.SessionID,
					ExitCode:      event.ExitCode,
				}
			}
			delete(c.recentExit, key)
		}
	}
	c.mu.Unlock()
	if statusEvent != nil {
		c.emitStatusEvent(*statusEvent)
	}
}

func (c *Coordinator) Status(ctx context.Context) (StatusResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	binding := c.state.Active
	if binding == nil {
		c.mu.Unlock()
		return StatusResult{State: "idle"}, nil
	}
	bindingCopy := *binding
	turn := c.activeTurn
	if turn != nil {
		copied := *turn
		turn = &copied
	}
	ws := c.workspaceByIDLocked(binding.WorkspaceID)
	var wsCopy Workspace
	if ws != nil {
		wsCopy = *ws
	}
	c.mu.Unlock()

	result := StatusResult{
		State:         "idle",
		Active:        false,
		WorkspaceID:   bindingCopy.WorkspaceID,
		WorkspaceName: wsCopy.Name,
		Harness:       bindingCopy.Harness,
		HarnessLabel:  c.labelFor(bindingCopy.Harness),
		SessionID:     bindingCopy.SessionID,
	}
	if turn != nil {
		result.State = turn.Status
		result.Active = turn.Status == "starting" || turn.Status == "live"
		result.ExitCode = turn.ExitCode
		result.Error = turn.Error
	}
	if c.host != nil && bindingCopy.SessionID != "" {
		if snapshot, err := c.host.SessionSnapshot(ctx, bindingCopy.SessionID); err == nil {
			result.State = snapshot.Status
			result.Active = snapshot.Status == "starting" || snapshot.Status == "live"
			result.ExitCode = snapshot.ExitCode
			if snapshot.Error != nil {
				result.Error = *snapshot.Error
			}
			c.mu.Lock()
			if c.activeTurn != nil && c.activeTurn.SessionID == snapshot.SessionID {
				c.activeTurn.Status = snapshot.Status
				c.activeTurn.ExitCode = snapshot.ExitCode
				if snapshot.Error != nil {
					c.activeTurn.Error = *snapshot.Error
				}
				if snapshot.IncarnationID != "" {
					c.activeTurn.IncarnationID = snapshot.IncarnationID
				}
			}
			c.mu.Unlock()
		}
	}
	return result, nil
}

func (c *Coordinator) Stop(ctx context.Context) (DispatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	turn := c.activeTurn
	if turn != nil {
		copied := *turn
		turn = &copied
	}
	ws := c.workspaceByIDLocked(func() string {
		if c.state.Active != nil {
			return c.state.Active.WorkspaceID
		}
		return ""
	}())
	label := ""
	wsName := ""
	if turn != nil {
		label = c.harnessLabelLocked(turn.Harness)
	}
	if ws != nil {
		wsName = ws.Name
	}
	c.mu.Unlock()
	if turn == nil || (turn.Status != "starting" && turn.Status != "live") {
		return DispatchResult{Status: "idle", Message: "No coding task is running."}, nil
	}
	if c.host == nil {
		return DispatchResult{}, errors.New("Agent Host is not configured")
	}
	payload, err := c.host.Kill(ctx, turn.SessionID, turn.IncarnationID)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("stop coding task: %w", err)
	}
	message := fmt.Sprintf("Stopping %s in %s.", label, wsName)
	if !payload.Signaled {
		message = fmt.Sprintf("%s is no longer running.", label)
	}
	return DispatchResult{
		Status:        "stop_requested",
		WorkspaceID:   turn.WorkspaceID,
		WorkspaceName: wsName,
		Harness:       turn.Harness,
		HarnessLabel:  label,
		SessionID:     turn.SessionID,
		Message:       message,
	}, nil
}

func (c *Coordinator) labelFor(harnessID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.harnessLabelLocked(harnessID)
}
