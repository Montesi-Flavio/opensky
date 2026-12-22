package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

const summary = "Riassunto ultime email: Tra i messaggi recenti ci sono comunicazioni di servizio, auguri di buone feste e notifiche."

func field(text string) desktop.FocusedText {
	return desktop.FocusedText{Role: "document", Text: text}
}

func TestCompareTypedText(t *testing.T) {
	garbled := "Riassunto ultime email: Tra i messaggi recenti " + strings.Repeat(".", 70)
	other := field("6")
	other.Rect.X = 40
	protected := desktop.FocusedText{Role: "textfield", Sensitive: true}
	tests := []struct {
		name          string
		before, after desktop.FocusedText
		typed         string
		want          typedTextOutcome
	}{
		{"exact", field(""), field(summary), summary, typedTextMatches},
		{"appended", field("Ciao. "), field("Ciao. " + summary), summary, typedTextMatches},
		{"wrapping and quotes", field(""), field("L’ultima\r\n    riga…"), "L'ultima\nriga...", typedTextMatches},
		{"garbled", field(""), field(garbled), summary, typedTextDiffers},
		{"garbled after old text", field("Vecchio"), field("Vecchio" + garbled), summary, typedTextDiffers},
		{"garbled lines", field(""), field("Uno " + strings.Repeat(".", 30)), "Uno due tre\nquattro cinque", typedTextDiffers},
		{"masked number", field(""), field("(051) 123-4567"), "0511234567", typedTextSimilar},
		{"auto-corrected word", field(""), field("Perché il messaggio di prova è arrivato"), "Perche il messaggio di prova e arrivato", typedTextSimilar},
		{"not updated", field("The editor is not accessible"), field("The editor is not accessible"), "abc", typedTextUnknown},
		{"submitted", field(""), field(""), "ciao\n", typedTextUnknown},
		{"earlier lines submitted", field(""), field("due"), "uno\ndue!", typedTextUnknown},
		{"moved to the next box", field(""), other, "123456", typedTextUnknown},
		{"tab to another field", field(""), field("Rossi"), "Mario\tRoss", typedTextUnknown},
		{"password", field(""), protected, "segreto", typedTextUnknown},
		{"unknown control", desktop.FocusedText{Role: "text"}, desktop.FocusedText{Role: "text", Text: "C:\\>"}, "dir", typedTextUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := compareTypedText(tt.before, tt.after, tt.typed); got.outcome != tt.want {
				t.Fatalf("outcome = %d (found %q), want %d", got.outcome, got.found, tt.want)
			}
		})
	}
}

// typedTextBridge shows a scripted field, one entry per read; the last repeats.
type typedTextBridge struct {
	*desktop.MockBridge
	fields []desktop.FocusedText
	reads  int
}

func (b *typedTextBridge) ReadFocusedText(context.Context, desktop.WindowInfo, int) (desktop.FocusedText, error) {
	current := b.fields[min(b.reads, len(b.fields)-1)]
	b.reads++
	return current, nil
}

func typeInto(t *testing.T, bridge *typedTextBridge, text string, change func(*ToolEnv)) ToolResult {
	t.Helper()
	input, _ := json.Marshal(map[string]string{"text": text})
	env := newTestEnv(t, bridge)
	observed := ObserveTool{}.Execute(context.Background(), model.ToolCall{ID: "o", Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !observed.OK {
		t.Fatalf("observe: %+v", observed)
	}
	if change != nil {
		change(&env)
	}
	return TypeTool{}.Execute(context.Background(), model.ToolCall{ID: "c", Name: "type", Input: input}, env)
}

func TestTypeToolWaitsForTheFieldToShowTheText(t *testing.T) {
	bridge := &typedTextBridge{MockBridge: desktop.NewMockBridge(), fields: []desktop.FocusedText{
		field(""), field(summary[:10]), field(summary[:40]), field(summary),
	}}
	result := typeInto(t, bridge, summary, nil)
	if !result.OK || result.Verdict == nil || result.Verdict.Kind != verify.VerdictConfirmed || result.Verdict.Source != "readback" {
		t.Fatalf("result = %+v, verdict = %+v", result, result.Verdict)
	}
	if bridge.reads != 4 {
		t.Fatalf("reads = %d, want 4", bridge.reads)
	}
}

func TestTypeToolFailsOnGarbledText(t *testing.T) {
	bridge := &typedTextBridge{MockBridge: desktop.NewMockBridge(), fields: []desktop.FocusedText{
		field(""), field("Riassunto ultime email: Tra i messaggi recenti ......................"),
	}}
	result := typeInto(t, bridge, summary, nil)
	if result.OK || !result.TextMismatch || result.Status != StatusFailed || !strings.Contains(result.Error, "recenti ....") {
		t.Fatalf("result = %+v", result)
	}
	if result.Verdict == nil || result.Verdict.Kind != verify.VerdictContradicted {
		t.Fatalf("verdict = %+v", result.Verdict)
	}
}

func TestTypeToolLeavesPasswordsAndDisabledChecksAlone(t *testing.T) {
	password := &typedTextBridge{MockBridge: desktop.NewMockBridge(), fields: []desktop.FocusedText{{Role: "textfield", Sensitive: true}}}
	if result := typeInto(t, password, "segreto", nil); !result.OK || result.Verdict != nil || password.reads != 1 {
		t.Fatalf("password: result = %+v after %d reads", result, password.reads)
	}
	off := &typedTextBridge{MockBridge: desktop.NewMockBridge(), fields: []desktop.FocusedText{field("")}}
	if result := typeInto(t, off, "ciao", func(env *ToolEnv) { env.SkipReadBack = true }); !result.OK || off.reads != 0 {
		t.Fatalf("disabled: result = %+v after %d reads", result, off.reads)
	}
}
