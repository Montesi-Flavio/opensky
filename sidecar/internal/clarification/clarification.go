// Package clarification detects ambiguous voice instructions before a
// side-effect tool executes. It is a harness gate, not a prompt hint: callers
// can observe decisions in shadow mode or reject ambiguous actions in enforce
// mode.
package clarification

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

type Mode string

const (
	ModeOff     Mode = "off"
	ModeShadow  Mode = "shadow"
	ModeEnforce Mode = "enforce"
)

func ParseMode(raw string) (Mode, error) {
	switch Mode(strings.ToLower(strings.TrimSpace(raw))) {
	case "", ModeOff:
		return ModeOff, nil
	case ModeShadow:
		return ModeShadow, nil
	case ModeEnforce:
		return ModeEnforce, nil
	default:
		return "", fmt.Errorf("unknown clarification gate mode %q (want off, shadow, or enforce)", raw)
	}
}

type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Input struct {
	UserText       string
	RecentTurns    []Turn
	ToolName       string
	Arguments      json.RawMessage
	ExpectedEffect string
	Window         desktop.WindowInfo
}

type Decision struct {
	NeedsClarification bool   `json:"needs_clarification"`
	Question           string `json:"question,omitempty"`
	Reason             string `json:"reason,omitempty"`
	Source             string `json:"source,omitempty"`
}

type Analyzer interface {
	Assess(ctx context.Context, in Input) (Decision, error)
}

// Rules is the deterministic, zero-latency analyzer for obvious ambiguous
// phrasing. It is deliberately high precision: a match blocks action, so it
// only covers missing-referent target phrases and destination-only movement
// commands that lack any digital target cue.
type Rules struct{}

var (
	enGenericButton = regexp.MustCompile(`(?i)\b(?:click|press|tap|hit|choose|select|pick|open)\s+(?:on\s+)?(?:the|that|this|a|an)\s+(?:button|link|tab|field|input|box|item|option|one|thing)(?:\s+(?:please|now))*\s*[.!?]*$`)
	enBareButton    = regexp.MustCompile(`(?i)\b(?:click|press|tap|hit|open)\s+(?:button|link|tab|field|item|option)(?:\s+(?:please|now))*\s*[.!?]*$`)
	enPronounOnly   = regexp.MustCompile(`(?i)\b(?:click|press|tap|hit|choose|select|pick)\s+(?:it|that|this|them)\s*[.!?]*$`)
	enMoveTo        = regexp.MustCompile(`(?i)^\s*(?:please\s+)?(?:move|moved|go|went|navigate|navigated|switch|switched|transfer|transferred|take|bring|send|put)\s+(?:me\s+)?to\s+(.+?)\s*[.!?]*$`)
	zhGenericButton = regexp.MustCompile(`(?:请)?(?:点击|点|按|选|打开)\s*(?:一下)?\s*(?:这个|那个)?\s*(?:按钮|链接|标签|输入框|选项)\s*[。.!！?？]*$`)
	zhPronounOnly   = regexp.MustCompile(`(?:请)?(?:点击|点|按|选|打开)\s*(?:一下)?\s*(?:它|这个|那个)\s*[。.!！?？]*$`)
	zhMoveTo        = regexp.MustCompile(`^\s*(?:请)?\s*(?:移动|搬|移|去|转到|切换到)\s*(?:到)?\s*(.+?)\s*[。.!！?？]*$`)
)

// genericToolQueries are target queries that still do not identify a control.
// A model call carrying one of these must not bypass the ambiguity gate.
var genericToolQueries = map[string]bool{
	"按钮": true, "链接": true, "标签": true, "输入框": true, "选项": true,
	"菜单": true, "子菜单": true, "元素": true, "控件": true,
	"这个": true, "那个": true, "它": true, "这里": true, "那里": true,
	"当前鼠标位置": true, "鼠标位置": true, "当前鼠标": true, "当前光标位置": true,
	"button": true, "link": true, "tab": true, "field": true, "input": true,
	"box": true, "item": true, "option": true, "element": true, "control": true,
	"menu": true, "submenu": true, "it": true, "this": true, "that": true,
	"here": true, "there": true, "cursor": true, "current mouse position": true,
}

func normalizeToolQuery(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.Trim(value, "\"'`.,!?;:，。！？；：")
	return strings.Join(strings.Fields(value), " ")
}

func isGenericToolQuery(value string) bool {
	normalized := normalizeToolQuery(value)
	if normalized == "" {
		return true
	}
	if genericToolQueries[normalized] {
		return true
	}
	compact := strings.ReplaceAll(normalized, " ", "")
	if genericToolQueries[compact] {
		return true
	}
	// A label like "赞同数按钮" or "内容管理子菜单" is specific. Only a bare
	// control noun ("按钮", "button", "这个按钮") is too vague to bypass.
	for _, suffix := range []string{"按钮", "链接", "标签", "输入框", "选项", "子菜单", "菜单", "元素", "控件"} {
		if strings.HasSuffix(compact, suffix) {
			stem := strings.TrimSuffix(compact, suffix)
			if stem == "" || genericToolQueries[stem] || stem == "这个" || stem == "那个" || stem == "该" {
				return true
			}
		}
	}
	for _, suffix := range []string{"button", "link", "tab", "field", "input", "box", "item", "option", "submenu", "menu", "element", "control"} {
		words := strings.Fields(normalized)
		if len(words) > 0 && words[len(words)-1] == suffix {
			without := strings.Join(words[:len(words)-1], " ")
			if without == "" || genericToolQueries[without] || without == "the" || without == "this" || without == "that" || without == "a" {
				return true
			}
		}
	}
	return false
}

// hasSpecificToolTarget reports whether a side-effect tool call already names
// a concrete control (an element id from observe, or a specific visible
// label). The deterministic ambiguity rules exist to catch guesses; a call
// with a real target should not be rejected solely because the user's phrase
// used a pronoun such as "点击它".
func hasSpecificToolTarget(arguments json.RawMessage) bool {
	if len(arguments) == 0 {
		return false
	}
	var payload map[string]any
	if err := json.Unmarshal(arguments, &payload); err != nil {
		return false
	}
	check := func(value any) bool {
		target, ok := value.(map[string]any)
		if !ok {
			return false
		}
		if id, ok := target["element_id"].(string); ok && strings.TrimSpace(id) != "" {
			return true
		}
		if query, ok := target["query"].(string); ok && strings.TrimSpace(query) != "" && !isGenericToolQuery(query) {
			return true
		}
		return false
	}
	for _, key := range []string{"target", "from", "to"} {
		if value, ok := payload[key]; ok && check(value) {
			return true
		}
	}
	return false
}

var digitalTargetCues = []string{
	"http", "www.", ".com", ".org", ".net", ".io", ".cn", ".dev",
	"app", "application", "window", "tab", "folder", "file", "page",
	"website", "site", "browser", "chrome", "edge", "safari", "firefox",
	"map", "maps", "settings", "workspace", "desktop", "screen", "url",
	"网页", "浏览器", "地图", "应用", "软件", "窗口", "标签", "文件夹",
	"文件", "网站", "设置", "工作区", "桌面", "屏幕", "网址", "链接",
}

func (Rules) Assess(_ context.Context, in Input) (Decision, error) {
	text := strings.TrimSpace(in.UserText)
	if text == "" {
		return Decision{}, nil
	}
	chinese := containsCJK(text)
	specificTarget := hasSpecificToolTarget(in.Arguments)
	if !specificTarget && (enGenericButton.MatchString(text) || enBareButton.MatchString(text) || zhGenericButton.MatchString(text)) {
		question := "Which button do you mean?"
		if chinese {
			question = "你指的是哪个按钮？"
		}
		return Decision{
			NeedsClarification: true,
			Question:           question,
			Reason:             "unspecified button target",
			Source:             "rules",
		}, nil
	}
	if !specificTarget && (enPronounOnly.MatchString(text) || zhPronounOnly.MatchString(text)) {
		question := "Which element do you mean?"
		if chinese {
			question = "你指的是哪个元素？"
		}
		return Decision{
			NeedsClarification: true,
			Question:           question,
			Reason:             "unresolved pronoun target",
			Source:             "rules",
		}, nil
	}
	var destination string
	switch {
	case enMoveTo.MatchString(text):
		m := enMoveTo.FindStringSubmatch(text)
		if len(m) > 1 {
			destination = strings.TrimSpace(m[1])
		}
	case zhMoveTo.MatchString(text):
		m := zhMoveTo.FindStringSubmatch(text)
		if len(m) > 1 {
			destination = strings.TrimSpace(m[1])
		}
	}
	if destination != "" && !hasDigitalTargetCue(destination) {
		question := fmt.Sprintf("What do you mean by moving to %s, and which app should I use?", destination)
		if chinese {
			question = fmt.Sprintf("请问你想把什么移动到%s，指的是哪个应用？", destination)
		}
		return Decision{
			NeedsClarification: true,
			Question:           question,
			Reason:             "movement destination has no app or object context",
			Source:             "rules",
		}, nil
	}
	return Decision{}, nil
}

func hasDigitalTargetCue(text string) bool {
	lower := strings.ToLower(text)
	for _, cue := range digitalTargetCues {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

func containsCJK(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Composite runs deterministic rules first and only calls the optional model
// analyzer when rules do not already prove ambiguity.
type Composite struct {
	Rules Analyzer
	Model Analyzer
}

func NewComposite(rules, model Analyzer) Analyzer {
	if rules == nil {
		rules = Rules{}
	}
	return &Composite{Rules: rules, Model: model}
}

func (c *Composite) Assess(ctx context.Context, in Input) (Decision, error) {
	if c == nil {
		return Decision{}, nil
	}
	if c.Rules != nil {
		decision, err := c.Rules.Assess(ctx, in)
		if err != nil {
			return Decision{}, err
		}
		if decision.NeedsClarification {
			return decision, nil
		}
	}
	if c.Model != nil {
		return c.Model.Assess(ctx, in)
	}
	return Decision{}, nil
}
