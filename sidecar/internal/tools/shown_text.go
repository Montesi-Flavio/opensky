package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// Some windows take keys without a text field: a calculator shows what they
// did in labels. There is nothing to read back, so the model is told which
// labels are new. Without that it may announce the result it expected.

const (
	shownTextTimeout  = 800 * time.Millisecond
	shownTextMax      = 4
	shownTextMaxRunes = 80
)

type shownTextReader struct {
	inspector desktop.ElementInspector
	window    desktop.WindowInfo
	before    map[string]bool
}

// startShownTextCheck reads the labels of the active window before keys are
// sent. focus is the control with the focus, nil when it is unknown or
// protected. It returns nil when that is a text field, which is read back
// instead, and when the model must not see the screen.
func startShownTextCheck(ctx context.Context, env ToolEnv, focus *typedTextReader) *shownTextReader {
	if focus == nil || env.ScreenHidden || isTextRole(focus.before.Role) {
		return nil
	}
	inspector, ok := env.Desktop.(desktop.ElementInspector)
	if !ok {
		return nil
	}
	r := &shownTextReader{inspector: inspector, window: focus.window}
	labels, ok := r.labels(ctx)
	if !ok {
		return nil
	}
	r.before = make(map[string]bool, len(labels))
	for _, label := range labels {
		r.before[label] = true
	}
	return r
}

func isTextRole(role string) bool {
	return role == "textfield" || role == "document" || role == "combobox"
}

func (r *shownTextReader) labels(ctx context.Context) ([]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, shownTextTimeout)
	defer cancel()
	elements, err := r.inspector.ListElements(ctx, r.window, maxObservedElements)
	if err != nil {
		return nil, false
	}
	var labels []string
	for _, el := range elements {
		if name := strings.TrimSpace(el.Name); el.Role == "text" && name != "" && !el.Sensitive {
			labels = append(labels, name)
		}
	}
	return labels, true
}

// report adds the labels that appeared to a successful result.
func (r *shownTextReader) report(ctx context.Context, result *ToolResult) {
	if r == nil || !result.OK || result.Window == nil || result.Window.ID != r.window.ID {
		return
	}
	labels, ok := r.labels(ctx)
	if !ok {
		return
	}
	var fresh []string
	for _, label := range labels {
		if r.before[label] {
			continue
		}
		r.before[label] = true
		if runes := []rune(label); len(runes) > shownTextMaxRunes {
			label = string(runes[:shownTextMaxRunes]) + "…"
		}
		fresh = append(fresh, fmt.Sprintf("%q", label))
		if len(fresh) == shownTextMax {
			break
		}
	}
	if len(fresh) > 0 {
		// A few digits may be too small a change for the screenshots, but the
		// text cannot tell whether it is the one wanted: the model must.
		changed := true
		result.Changed = &changed
		result.Verdict = &verify.Verdict{
			Kind: verify.VerdictUncertain, Source: "labels",
			Reason: "The text in the window changed; compare it with what was expected.", Confidence: 0.5,
		}
		result.Text = strings.TrimSuffix(result.Text, " No visible change detected.")
		result.Text += fmt.Sprintf(" Text that appeared in the window: %s. If this is not what the keys should have produced, the window is in another mode or state: fix that first.", strings.Join(fresh, ", "))
	}
}
