package tools

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	maxObservedElements = 150
	elementMatchTolPx   = 8
)

func inspectElements(ctx context.Context, env ToolEnv, window desktop.WindowInfo) ([]desktop.Element, bool) {
	inspector, ok := env.Desktop.(desktop.ElementInspector)
	if !ok {
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := inspector.ListElements(ctx, window, maxObservedElements)
	if err != nil {
		return nil, false
	}
	return normalizeElements(raw, window, maxObservedElements), true
}

func normalizeElements(raw []desktop.Element, window desktop.WindowInfo, limit int) []desktop.Element {
	if limit <= 0 {
		limit = maxObservedElements
	}
	out := make([]desktop.Element, 0, len(raw))
	for _, el := range raw {
		el.Role = strings.ToLower(strings.TrimSpace(el.Role))
		el.Name = strings.TrimSpace(el.Name)
		el.Value = strings.TrimSpace(el.Value)
		el.Description = strings.TrimSpace(el.Description)
		el.Identifier = strings.TrimSpace(el.Identifier)
		el.Layer = strings.ToLower(strings.TrimSpace(el.Layer))
		if el.Role == "" || el.Rect.Width <= 0 || el.Rect.Height <= 0 {
			continue
		}
		if window.Rect.Width > 0 && window.Rect.Height > 0 {
			cx := el.Rect.X + el.Rect.Width/2
			cy := el.Rect.Y + el.Rect.Height/2
			if cx < window.Rect.X || cx >= window.Rect.X+window.Rect.Width ||
				cy < window.Rect.Y || cy >= window.Rect.Y+window.Rect.Height {
				continue
			}
			el.Rect = clampElementRect(el.Rect, window.Rect)
			if el.Rect.Width <= 0 || el.Rect.Height <= 0 {
				continue
			}
		}
		if el.Sensitive {
			el.Value = ""
		}
		out = append(out, el)
	}
	sort.SliceStable(out, func(i, j int) bool {
		li := elementLayerRank(out[i].Layer)
		lj := elementLayerRank(out[j].Layer)
		if li != lj {
			return li > lj
		}
		if out[i].Rect.Y != out[j].Rect.Y {
			return out[i].Rect.Y < out[j].Rect.Y
		}
		if out[i].Rect.X != out[j].Rect.X {
			return out[i].Rect.X < out[j].Rect.X
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > limit {
		out = out[:limit]
	}
	for i := range out {
		out[i].ID = "e" + itoa(i+1)
	}
	return out
}

func elementLayerRank(layer string) int {
	switch strings.ToLower(strings.TrimSpace(layer)) {
	case "dialog":
		return 4
	case "sheet":
		return 3
	case "popover":
		return 2
	case "menu":
		return 1
	default:
		return 0
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func clampElementRect(rect, bounds desktop.Rect) desktop.Rect {
	x0 := maxInt(rect.X, bounds.X)
	y0 := maxInt(rect.Y, bounds.Y)
	x1 := minInt(rect.X+rect.Width, bounds.X+bounds.Width)
	y1 := minInt(rect.Y+rect.Height, bounds.Y+bounds.Height)
	if x1 <= x0 || y1 <= y0 {
		return desktop.Rect{}
	}
	return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func elementCenterNormalized(rect, window desktop.Rect) (int, int) {
	if window.Width <= 0 || window.Height <= 0 {
		return 0, 0
	}
	// Reuse the same center and normalized coordinate math as bounds targets.
	return boundsCenterNormalized(rect, window)
}

func elementInfoList(elements []desktop.Element, window desktop.WindowInfo) []ElementInfo {
	if len(elements) == 0 {
		return nil
	}
	out := make([]ElementInfo, 0, len(elements))
	for _, el := range elements {
		x, y := elementCenterNormalized(el.Rect, window.Rect)
		out = append(out, ElementInfo{
			ID:          el.ID,
			Role:        el.Role,
			Name:        el.Name,
			Value:       el.Value,
			Description: el.Description,
			Enabled:     el.Enabled,
			Focused:     el.Focused,
			Layer:       el.Layer,
			Sensitive:   el.Sensitive,
			X:           x,
			Y:           y,
		})
	}
	return out
}

var nonElementQueries = map[string]bool{
	"当前鼠标位置": true, "鼠标位置": true, "当前鼠标": true, "鼠标": true,
	"当前光标位置": true, "光标位置": true,
	"cursor": true, "current mouse position": true, "mouse position": true,
	"current cursor position": true, "here": true, "there": true,
	"这里": true, "那里": true, "这个位置": true, "那个位置": true,
}

var genericElementQueries = map[string]bool{
	"按钮": true, "链接": true, "标签": true, "输入框": true, "选项": true,
	"菜单": true, "子菜单": true, "元素": true, "控件": true, "这个": true, "那个": true, "它": true,
	"button": true, "link": true, "tab": true, "field": true, "input": true,
	"box": true, "item": true, "option": true, "element": true, "control": true,
	"menu": true, "submenu": true, "it": true, "this": true, "that": true,
}

func normalizeQueryText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func compactQueryText(value string) string {
	return strings.ReplaceAll(normalizeQueryText(value), " ", "")
}

func isInvalidElementQuery(query string) bool {
	normalized := normalizeQueryText(query)
	if normalized == "" {
		return true
	}
	compact := compactQueryText(query)
	if nonElementQueries[normalized] || nonElementQueries[compact] {
		return true
	}
	if genericElementQueries[normalized] || genericElementQueries[compact] {
		return true
	}
	for _, prefix := range []string{"这个", "那个", "该", "the ", "this ", "that ", "a ", "an "} {
		rest := strings.TrimSpace(strings.TrimPrefix(normalized, prefix))
		if rest == normalized {
			continue
		}
		if genericElementQueries[rest] || genericElementQueries[compactQueryText(rest)] {
			return true
		}
	}
	return false
}

// labelRoleWords are words a model adds to a label that its control does not
// show, besides genericElementQueries.
var labelRoleWords = map[string]bool{
	"icon": true, "checkbox": true, "图标": true,
	"pulsante": true, "bottone": true, "tasto": true, "icona": true, "collegamento": true,
	"scheda": true, "campo": true, "voce": true, "casella": true,
}

// scoreElementField compares a target query with one accessibility field: the
// same text, or the same text plus a role word ("Save button", "赞同数按钮").
// Containment is not a match: "Pausa" must not press "Riprendi · In pausa",
// nor "Salva con nome" press "Salva". Those are left to the grounder, which
// weighs them against the text on screen.
func scoreElementField(query, field string) float64 {
	q := compactQueryText(query)
	f := compactQueryText(field)
	if q == "" || f == "" {
		return 0
	}
	if q == f {
		return 1.0
	}
	for _, rest := range []string{strings.TrimPrefix(q, f), strings.TrimSuffix(q, f)} {
		if rest != q && (genericElementQueries[rest] || labelRoleWords[rest]) {
			return 0.82
		}
	}
	return 0
}

// matchElementByQuery resolves a model/user target query against the current
// accessibility element table before paying for a visual grounding call. It is
// intentionally conservative: a match must be unique and reasonably strong.
// Two controls with the same label are not unique, unless one is drawn on the
// other, as a button and its text are.
func matchElementByQuery(elements []desktop.Element, query string) (desktop.Element, float64, bool) {
	if len(elements) == 0 || isInvalidElementQuery(query) {
		return desktop.Element{}, 0, false
	}
	type candidate struct {
		el        desktop.Element
		score     float64
		matchLen  int
		layerRank int
	}
	var candidates []candidate
	for _, el := range elements {
		if el.Rect.Width <= 0 || el.Rect.Height <= 0 {
			continue
		}
		score := 0.0
		matchLen := 0
		fields := []string{el.Name, el.Description, el.Identifier, el.Value}
		for _, field := range fields {
			if s := scoreElementField(query, field); s > score {
				score = s
				matchLen = len([]rune(compactQueryText(field)))
			}
		}
		if score < 0.7 {
			continue
		}
		candidates = append(candidates, candidate{
			el: el, score: score, matchLen: matchLen, layerRank: elementLayerRank(el.Layer),
		})
	}
	if len(candidates) == 0 {
		return desktop.Element{}, 0, false
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].score-candidates[j].score) > 0.001 {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].matchLen != candidates[j].matchLen {
			return candidates[i].matchLen > candidates[j].matchLen
		}
		return candidates[i].layerRank > candidates[j].layerRank
	})
	best := candidates[0]
	if len(candidates) > 1 {
		second := candidates[1]
		if best.score-second.score < 0.08 && best.matchLen == second.matchLen && best.layerRank == second.layerRank &&
			!sameSpot(best.el.Rect, second.el.Rect) {
			return desktop.Element{}, 0, false
		}
	}
	return best.el, math.Min(best.score, 1.0), true
}

// sameSpot reports whether the center of one rectangle is inside the other.
func sameSpot(a, b desktop.Rect) bool {
	return rectHasCenter(a, b) || rectHasCenter(b, a)
}

func rectHasCenter(outer, inner desktop.Rect) bool {
	cx, cy := inner.X+inner.Width/2, inner.Y+inner.Height/2
	return cx >= outer.X && cx < outer.X+outer.Width && cy >= outer.Y && cy < outer.Y+outer.Height
}

// elementsInROI returns the elements centered in roi, all of them without one.
func elementsInROI(elements []desktop.Element, roi *desktop.Rect) []desktop.Element {
	if roi == nil {
		return elements
	}
	var out []desktop.Element
	for _, el := range elements {
		if rectHasCenter(*roi, el.Rect) {
			out = append(out, el)
		}
	}
	return out
}

const maxActionElements = 24

var actionableElementRoles = map[string]bool{
	"button": true, "splitbutton": true, "link": true, "tab": true, "tabitem": true,
	"menuitem": true, "menu": true, "checkbox": true, "radiobutton": true, "combobox": true,
	"textfield": true, "edit": true, "searchfield": true, "textarea": true,
	"listitem": true, "treeitem": true, "slider": true, "spinner": true, "option": true,
	"switch": true, "toggle": true, "image": true, "custom": true,
	"document": true, "dataitem": true, // Windows: text editors and web pages, rows such as emails
}

func truncateElementText(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

// actionElementInfoList returns a compact, actionable subset of the fresh
// accessibility table for post-action tool results. Sending all 150 elements
// after every action bloats the realtime conversation context; the model only
// needs the controls it can target. Full tables remain available via observe.
func actionElementInfoList(elements []desktop.Element, window desktop.WindowInfo) []ElementInfo {
	filtered := make([]desktop.Element, 0, maxActionElements)
	for _, el := range elements {
		role := strings.ToLower(strings.TrimSpace(el.Role))
		if !actionableElementRoles[role] {
			continue
		}
		copied := el
		copied.Name = truncateElementText(copied.Name, 40)
		copied.Description = ""
		copied.Value = ""
		copied.Layer = ""
		copied.Focused = false
		copied.Sensitive = false
		filtered = append(filtered, copied)
		if len(filtered) >= maxActionElements {
			break
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return elementInfoList(filtered, window)
}

// findElementMatch re-finds an element after a fresh accessibility scan. IDs
// are presentation-local, so matching uses stable identity first and then
// role/name/layer with a bounded center tolerance.
func findElementMatch(fresh []desktop.Element, want desktop.Element) (desktop.Element, bool) {
	if len(fresh) == 0 {
		return desktop.Element{}, false
	}
	wantCenterX, wantCenterY := rectCenter(want.Rect)
	if want.Identifier != "" {
		for _, el := range fresh {
			if el.Identifier == want.Identifier && strings.EqualFold(el.Role, want.Role) &&
				strings.EqualFold(el.Name, want.Name) {
				if centerDistance(el.Rect, wantCenterX, wantCenterY) <= elementMatchTolPx {
					return el, true
				}
			}
		}
	}
	bestIdx := -1
	bestDist := math.MaxFloat64
	for i, el := range fresh {
		if !strings.EqualFold(el.Role, want.Role) {
			continue
		}
		if !strings.EqualFold(el.Name, want.Name) {
			continue
		}
		if want.Layer != "" && el.Layer != want.Layer {
			continue
		}
		dist := centerDistance(el.Rect, wantCenterX, wantCenterY)
		if dist <= elementMatchTolPx && dist < bestDist {
			bestIdx = i
			bestDist = dist
		}
	}
	if bestIdx < 0 {
		return desktop.Element{}, false
	}
	return fresh[bestIdx], true
}

func (e ToolEnv) seenElements() []desktop.Element {
	if len(e.SeenElements) > 0 {
		return e.SeenElements
	}
	_, elements := e.State.Elements()
	return elements
}

func isCollectionRole(role string) bool {
	switch role {
	case "list", "tree", "table", "datagrid":
		return true
	}
	return false
}

// checkNotWholeList refuses a click on a list as a whole: it would land on
// whichever item happens to be in the middle.
func checkNotWholeList(env ToolEnv, target ResolvedTarget) error {
	if target.Element == nil || env.State == nil || !isCollectionRole(target.Element.Role) {
		return nil
	}
	list := target.Element.Rect
	x, y := rectCenter(list)
	for _, el := range env.seenElements() {
		r := el.Rect
		if isCollectionRole(el.Role) || r.Width*r.Height*2 > list.Width*list.Height || !rectHasCenter(list, r) ||
			!rectHasCenter(r, desktop.Rect{X: x, Y: y}) {
			continue
		}
		return fmt.Errorf("target_invalid: %s is the whole %s, not one item: the click would land on whatever is in its middle. Click the item you want by its own element_id or visible label", target.Element.ID, target.Element.Role)
	}
	return nil
}

func rectCenter(r desktop.Rect) (int, int) {
	return r.X + r.Width/2, r.Y + r.Height/2
}

func centerDistance(r desktop.Rect, x, y int) float64 {
	cx, cy := rectCenter(r)
	return math.Hypot(float64(cx-x), float64(cy-y))
}
