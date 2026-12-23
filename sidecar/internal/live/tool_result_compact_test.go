package live

import (
	"fmt"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

func TestEncodeToolResultJSONIsCompact(t *testing.T) {
	changed := true
	elements := make([]tools.ElementInfo, 0, 24)
	for i := 0; i < 24; i++ {
		elements = append(elements, tools.ElementInfo{
			ID:          fmt.Sprintf("e%d", i+1),
			Role:        "button",
			Name:        strings.Repeat("长", 80),
			Description: strings.Repeat("x", 200),
			Value:       strings.Repeat("v", 100),
			Enabled:     true,
			X:           100,
			Y:           200,
		})
	}
	window := desktop.WindowInfo{ID: "win_1", Title: "Google Maps", ProcessID: 42, ProcessName: "chrome"}
	encoded := encodeToolResultJSON(tools.ToolResult{
		Status:        tools.StatusVerified,
		OK:            true,
		Text:          "clicked e1. Visible screen change detected.",
		Changed:       &changed,
		ChangeRatio:   0.42,
		ElapsedMs:     1234,
		Window:        &window,
		Elements:      elements,
		ObservationID: "obs_1",
		Verdict: &verify.Verdict{
			Kind:       verify.VerdictConfirmed,
			Source:     "os",
			Reason:     strings.Repeat("reason ", 80),
			Confidence: 0.99,
			ElapsedMs:  55,
		},
	})
	if len(encoded) > 6144 {
		t.Fatalf("encoded tool result too large: %d bytes\n%s", len(encoded), encoded)
	}
	for _, unwanted := range []string{"processId", "processName", "elapsed_ms", "confidence", "change_ratio", "expected_effect", "source", "description", `"value"`} {
		if strings.Contains(encoded, unwanted) {
			t.Fatalf("encoded tool result retained %q: %s", unwanted, encoded)
		}
	}
	if !strings.Contains(encoded, `"kind":"confirmed"`) {
		t.Fatalf("compact verdict missing: %s", encoded)
	}

	unchanged := false
	encoded = encodeToolResultJSON(tools.ToolResult{
		Status:   tools.StatusVerified,
		OK:       true,
		Changed:  &unchanged,
		Elements: elements,
		Verdict:  &verify.Verdict{Kind: verify.VerdictContradicted},
		Text:     "No visible change detected.",
	})
	if strings.Contains(encoded, `"elements"`) {
		t.Fatalf("no-change result should omit elements: %s", encoded)
	}
}
