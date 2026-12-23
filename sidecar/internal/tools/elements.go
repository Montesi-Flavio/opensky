package tools

import (
	"context"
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

// queryRoleSuffixes are generic control words a model or user may append to a
// visible label ("Save button", "赞同数按钮", "内容管理子菜单"). They describe
// the kind of control, not its identity, so the AX-first matcher strips them
// before comparing a query with element names.
var queryRoleSuffixes = []string{
	"子菜单", "输入框", "下拉框", "按钮", "链接", "标签", "选项", "菜单", "控件", "元素", "窗口",
	"submenu", "button", "link", "tab", "field", "input", "checkbox", "option", "menuitem", "menu", "element", "control", "window",
}

var queryRoleHints = map[string][]string{
	"按钮":      {"button", "splitbutton", "menuitem"},
	"button":  {"button", "splitbutton", "menuitem"},
	"链接":      {"link"},
	"link":    {"link"},
	"标签":      {"tab", "tabitem"},
	"tab":     {"tab", "tabitem"},
	"输入框":     {"textfield", "edit", "combobox"},
	"field":   {"textfield", "edit", "combobox"},
	"input":   {"textfield", "edit", "combobox"},
	"选项":      {"option", "listitem", "menuitem", "checkbox", "radiobutton"},
	"option":  {"option", "listitem", "menuitem", "checkbox", "radiobutton"},
	"子菜单":     {"menuitem", "menu"},
	"菜单":      {"menuitem", "menu"},
	"menu":    {"menuitem", "menu"},
	"submenu": {"menuitem", "menu"},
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

// elementQueryCore strips generic control words from either end of a query.
// It returns the specific label text and the role hint, if one was present.
func elementQueryCore(query string) (string, string) {
	normalized := normalizeQueryText(query)
	if normalized == "" {
		return "", ""
	}
	fields := strings.Fields(normalized)
	roleHint := ""
	if len(fields) > 1 {
		last := fields[len(fields)-1]
		for _, suffix := range queryRoleSuffixes {
			if last == suffix {
				roleHint = suffix
				fields = fields[:len(fields)-1]
				break
			}
		}
	}
	core := strings.Join(fields, " ")
	if core == normalized {
		// CJK labels have no spaces. Try suffixes against the compact string.
		for _, suffix := range queryRoleSuffixes {
			if strings.HasSuffix(core, suffix) && len([]rune(core)) > len([]rune(suffix)) {
				roleHint = suffix
				core = strings.TrimSuffix(core, suffix)
				break
			}
			if strings.HasPrefix(core, suffix) && len([]rune(core)) > len([]rune(suffix)) {
				roleHint = suffix
				core = strings.TrimPrefix(core, suffix)
				break
			}
		}
	}
	core = strings.TrimSpace(core)
	return core, roleHint
}

func isInvalidElementQuery(query string) bool {
	normalized := normalizeQueryText(query)
	if normalized == "" {
		return true
	}
	if nonElementQueries[normalized] || nonElementQueries[compactQueryText(query)] {
		return true
	}
	core, _ := elementQueryCore(query)
	compactCore := compactQueryText(core)
	if compactCore == "" {
		return true
	}
	return genericElementQueries[normalized] || genericElementQueries[core] || genericElementQueries[compactCore]
}

func roleHintMatches(roleHint, role string) bool {
	if roleHint == "" {
		return false
	}
	for _, allowed := range queryRoleHints[roleHint] {
		if strings.EqualFold(role, allowed) {
			return true
		}
	}
	return false
}

func scoreElementField(core, roleHint, field string) float64 {
	f := normalizeQueryText(field)
	if f == "" || core == "" {
		return 0
	}
	cf := compactQueryText(core)
	ff := compactQueryText(field)
	if cf == ff {
		return 1.0
	}
	if len([]rune(ff)) >= 2 && strings.Contains(ff, cf) {
		return 0.86
	}
	if len([]rune(cf)) >= 2 && strings.Contains(cf, ff) {
		return 0.8
	}
	// English/space-separated word overlap: all specific query words present.
	qWords := strings.Fields(normalizeQueryText(core))
	fWords := strings.Fields(f)
	if len(qWords) > 0 && len(fWords) > 0 {
		matched := 0
		for _, qw := range qWords {
			for _, fw := range fWords {
				if qw == fw || (len([]rune(qw)) >= 2 && strings.Contains(fw, qw)) {
					matched++
					break
				}
			}
		}
		if matched == len(qWords) {
			return 0.78
		}
	}
	return 0
}

// matchElementByQuery resolves a model/user target query against the current
// accessibility element table before paying for a visual grounding call. It is
// intentionally conservative: a match must be unique and reasonably strong.
func matchElementByQuery(elements []desktop.Element, query string) (desktop.Element, float64, bool) {
	if len(elements) == 0 || isInvalidElementQuery(query) {
		return desktop.Element{}, 0, false
	}
	core, roleHint := elementQueryCore(query)
	if compactQueryText(core) == "" {
		return desktop.Element{}, 0, false
	}
	type candidate struct {
		el        desktop.Element
		score     float64
		layerRank int
	}
	var candidates []candidate
	for _, el := range elements {
		if el.Rect.Width <= 0 || el.Rect.Height <= 0 {
			continue
		}
		score := 0.0
		fields := []string{el.Name, el.Description, el.Identifier, el.Value}
		for _, field := range fields {
			if s := scoreElementField(core, roleHint, field); s > score {
				score = s
			}
		}
		if score == 0 {
			continue
		}
		if roleHint != "" {
			if roleHintMatches(roleHint, el.Role) {
				score += 0.08
			} else {
				// The query explicitly described a different control kind.
				score -= 0.12
			}
		}
		if score < 0.7 {
			continue
		}
		candidates = append(candidates, candidate{el: el, score: score, layerRank: elementLayerRank(el.Layer)})
	}
	if len(candidates) == 0 {
		return desktop.Element{}, 0, false
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].score-candidates[j].score) > 0.001 {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].layerRank > candidates[j].layerRank
	})
	best := candidates[0]
	if len(candidates) > 1 {
		second := candidates[1]
		if best.score-second.score < 0.08 && best.layerRank == second.layerRank &&
			normalizeQueryText(best.el.Name) != normalizeQueryText(second.el.Name) {
			return desktop.Element{}, 0, false
		}
	}
	return best.el, math.Min(best.score, 1.0), true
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

func rectCenter(r desktop.Rect) (int, int) {
	return r.X + r.Width/2, r.Y + r.Height/2
}

func centerDistance(r desktop.Rect, x, y int) float64 {
	cx, cy := rectCenter(r)
	return math.Hypot(float64(cx-x), float64(cy-y))
}
