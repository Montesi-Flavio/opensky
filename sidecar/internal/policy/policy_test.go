package policy

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseMode(t *testing.T) {
	for _, value := range []string{"dry-run", "REVIEW", " auto "} {
		if _, err := ParseMode(value); err != nil {
			t.Errorf("ParseMode(%q): %v", value, err)
		}
	}
	if _, err := ParseMode("invalid"); err == nil {
		t.Fatal("expected error for invalid policy mode")
	}
}

func TestIsSideEffect(t *testing.T) {
	for _, name := range []string{"observe", "observe_region", "wait_for_change", "mark", "plan", "done", "fail", "ask_user"} {
		if IsSideEffect(name) {
			t.Errorf("tool %q should be read-only", name)
		}
	}
	for _, name := range []string{"click", "type", "press", "scroll", "drag", "open_app", "open_url", "unknown_tool"} {
		if !IsSideEffect(name) {
			t.Errorf("tool %q should be side-effect", name)
		}
	}
}

func TestEvaluateModes(t *testing.T) {
	clickInput := json.RawMessage(`{"x":500,"y":300}`)

	t.Run("dry-run", func(t *testing.T) {
		engine := New(Config{Mode: ModeDryRun})
		if d := engine.Evaluate(Request{ToolName: "observe"}); d.Kind != Allow || d.SideEffect {
			t.Fatalf("observe decision = %+v", d)
		}
		d := engine.Evaluate(Request{ToolName: "click", Input: clickInput})
		if d.Kind != Deny || !d.SideEffect || !strings.Contains(d.Reason, "dry-run") {
			t.Fatalf("click decision = %+v", d)
		}
	})

	t.Run("review", func(t *testing.T) {
		engine := New(Config{Mode: ModeReview})
		if d := engine.Evaluate(Request{ToolName: "done"}); d.Kind != Allow {
			t.Fatalf("done decision = %+v", d)
		}
		d := engine.Evaluate(Request{ToolName: "click", Input: clickInput})
		if d.Kind != RequireApproval || !d.SideEffect || !strings.Contains(d.Reason, "review mode") {
			t.Fatalf("click decision = %+v", d)
		}
	})

	t.Run("auto", func(t *testing.T) {
		engine := New(Config{Mode: ModeAuto})
		d := engine.Evaluate(Request{ToolName: "click", Input: clickInput})
		if d.Kind != Allow || !d.SideEffect {
			t.Fatalf("click decision = %+v", d)
		}
	})
}

func TestSensitivePressAlwaysRequiresApproval(t *testing.T) {
	engine := New(Config{Mode: ModeAuto})
	sensitive := []string{
		`{"keys":["win","r"]}`,
		`{"keys":["ALT","F4"]}`,
		`{"keys":["control","shift","escape"]}`,
	}
	for _, input := range sensitive {
		d := engine.Evaluate(Request{ToolName: "press", Input: json.RawMessage(input)})
		if d.Kind != RequireApproval || !strings.Contains(d.Reason, "requires confirmation") {
			t.Errorf("input %s: decision = %+v", input, d)
		}
	}

	safe := []string{
		`{"keys":["ctrl","c"]}`,
		`{"keys":["enter"]}`,
		`{"keys":["shift","home"]}`,
	}
	for _, input := range safe {
		d := engine.Evaluate(Request{ToolName: "press", Input: json.RawMessage(input)})
		if d.Kind != Allow {
			t.Errorf("input %s: decision = %+v, want allow", input, d)
		}
	}
}

func TestActionLimit(t *testing.T) {
	engine := New(Config{Mode: ModeAuto, MaxActions: 2})
	if engine.Actions() != 0 {
		t.Fatalf("initial actions = %d", engine.Actions())
	}
	engine.RecordAction()
	engine.RecordAction()
	if engine.Actions() != 2 {
		t.Fatalf("actions = %d, want 2", engine.Actions())
	}
	d := engine.Evaluate(Request{ToolName: "click", Input: json.RawMessage(`{"x":1,"y":1}`)})
	if d.Kind != Deny || !strings.Contains(d.Reason, "action limit reached") {
		t.Fatalf("side-effect decision = %+v", d)
	}
	if d := engine.Evaluate(Request{ToolName: "observe"}); d.Kind != Allow {
		t.Fatalf("read-only tool should remain allowed: %+v", d)
	}
}

func TestWaitForSlot(t *testing.T) {
	engine := New(Config{Mode: ModeAuto, MinActionInterval: 50 * time.Millisecond})
	if err := engine.WaitForSlot(context.Background()); err != nil {
		t.Fatalf("WaitForSlot before any action: %v", err)
	}
	engine.RecordAction()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	err := engine.WaitForSlot(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitForSlot err = %v, want deadline exceeded", err)
	}

	noInterval := New(Config{Mode: ModeAuto})
	noInterval.RecordAction()
	if err := noInterval.WaitForSlot(context.Background()); err != nil {
		t.Fatalf("WaitForSlot without interval: %v", err)
	}
}

func TestDelIsAWordAndACommand(t *testing.T) {
	for text, want := range map[string]RiskClass{
		"Le richieste per i mesi del 2027 non si aprono.":   RiskSideEffect,
		"Riassunto del thread: il capo del reparto (Rossi)": RiskSideEffect,
		"La riunione del 12/01 e il file del cliente.":      RiskSideEffect,
		"El resumen del correo":                             RiskSideEffect,
		"del foo.txt":                                       RiskDestructive,
		"DEL /q *.tmp":                                      RiskDestructive,
		"cd temp && del foo":                                RiskDestructive,
		"cd temp\ndel foo":                                  RiskDestructive,
		"cmd /c del foo":                                    RiskDestructive,
		`cmd /c "del foo"`:                                  RiskDestructive,
		"powershell -Command del foo":                       RiskDestructive,
		"for %f in (*) do del %f":                           RiskDestructive,
		`dir x del "C:\\my temp\\a.txt"`:                    RiskDestructive,
		`La nota del "Grande Hotel"`:                        RiskSideEffect,
		`start del C:\\temp\\a.txt`:                         RiskDestructive,
	} {
		input, _ := json.Marshal(map[string]string{"text": text})
		if got, reason := ClassifyRisk("type", input); got != want {
			t.Errorf("%q: %v (%s), want %v", text, got, reason, want)
		}
	}
}

func TestDestructiveRiskRequiresApprovalInAutoMode(t *testing.T) {
	engine := New(Config{Mode: ModeAuto})
	cases := []struct {
		tool  string
		input string
	}{
		{"type", `{"text":"rm -rf /tmp/demo"}`},
		{"type", `{"text":"Remove-Item C:\\demo -Recurse"}`},
		{"press", `{"keys":["delete"]}`},
		{"press", `{"keys":["ctrl","enter"]}`},
		{"click", `{"target":{"query":"Delete account"},"expected_effect":"The account is deleted."}`},
		{"click", `{"target":{"query":"Submit order"},"expected_effect":"Order submitted"}`},
	}
	for _, tc := range cases {
		d := engine.Evaluate(Request{ToolName: tc.tool, Input: json.RawMessage(tc.input)})
		if d.Kind != RequireApproval || d.Risk != RiskDestructive || !strings.Contains(d.Reason, "destructive") && !strings.Contains(d.Reason, "requires confirmation") {
			t.Errorf("%s %s: decision = %+v", tc.tool, tc.input, d)
		}
	}
	safe := engine.Evaluate(Request{ToolName: "click", Input: json.RawMessage(`{"target":{"query":"Save"},"expected_effect":"The profile name is saved."}`)})
	if safe.Kind != Allow || safe.Risk != RiskSideEffect {
		t.Fatalf("safe click should be allowed in auto: %+v", safe)
	}
}
