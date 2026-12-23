package clarification

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRulesDetectAmbiguity(t *testing.T) {
	cases := []string{
		"Click the button.",
		"Click the button please.",
		"Click the button now",
		"click button",
		"Click it.",
		"Move to Australia.",
		"Moved to Australia.",
		"移动到澳大利亚。",
		"请点击按钮。",
		"点击那个按钮",
		"点击它",
	}
	for _, text := range cases {
		decision, err := (Rules{}).Assess(context.Background(), Input{UserText: text})
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if !decision.NeedsClarification || decision.Question == "" {
			t.Fatalf("%q: expected clarification, got %+v", text, decision)
		}
	}
}

func TestRulesAllowClearInstructions(t *testing.T) {
	cases := []string{
		"Click the button labeled Save",
		"Click the button in the top-right corner",
		"Click the Issues button.",
		"Click the launch button.",
		"Click that issues button.",
		"Type Alice into the name field and click the save button.",
		"请点击 Issues 按钮。",
		"Scroll down to the bottom of the fixture page and click the launch button.",
		"Navigate to the fixture page.",
		"Go to google.com.",
		"Move to the fixture page.",
		"Read the build ID on the page.",
		"移动到设置窗口。",
	}
	for _, text := range cases {
		decision, err := (Rules{}).Assess(context.Background(), Input{UserText: text})
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if decision.NeedsClarification {
			t.Fatalf("%q: unexpected clarification: %+v", text, decision)
		}
	}
}

func TestOpenAIAnalyzer(t *testing.T) {
	var sawBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("missing auth header")
		}
		_ = json.NewDecoder(r.Body).Decode(&sawBody)
		content := "```json\n{\"needs_clarification\":true,\"question\":\"Which button?\",\"reason\":\"target missing\"}\n```"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
		})
	}))
	defer server.Close()
	analyzer, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL + "/v1", Model: "text-test", APIKey: "test-key", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := analyzer.Assess(context.Background(), Input{
		UserText:    "Click the button.",
		ToolName:    "click",
		Arguments:   json.RawMessage(`{"target":{"point":{"x":500,"y":500}}}`),
		RecentTurns: []Turn{{Role: "user", Text: "Click the button."}},
	})
	if err != nil {
		t.Fatalf("Assess: %v", err)
	}
	if !decision.NeedsClarification || decision.Question != "Which button?" || decision.Source != "model" {
		t.Fatalf("decision = %+v", decision)
	}
	if sawBody["model"] != "text-test" {
		t.Fatalf("model = %#v", sawBody["model"])
	}
}

func TestCompositeRulesShortCircuit(t *testing.T) {
	called := false
	model := analyzerFunc(func(context.Context, Input) (Decision, error) {
		called = true
		return Decision{}, nil
	})
	composite := NewComposite(Rules{}, model)
	decision, err := composite.Assess(context.Background(), Input{UserText: "Click the button."})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.NeedsClarification || called {
		t.Fatalf("rules should short-circuit model: decision=%+v called=%v", decision, called)
	}
	decision, err = composite.Assess(context.Background(), Input{UserText: "Click the Issues button."})
	if err != nil {
		t.Fatal(err)
	}
	if !called || decision.NeedsClarification {
		t.Fatalf("clear text should delegate to model: decision=%+v called=%v", decision, called)
	}
}

func TestOpenAIAnalyzerErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream failed with secret-key"))
	}))
	defer server.Close()
	analyzer, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "m", APIKey: "secret-key"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = analyzer.Assess(context.Background(), Input{UserText: "Click the Issues button."})
	if err == nil {
		t.Fatal("expected HTTP error")
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("credential leaked: %v", err)
	}
	if _, err := ParseMode("bogus"); err == nil {
		t.Fatal("expected invalid mode error")
	}
}

type analyzerFunc func(context.Context, Input) (Decision, error)

func (f analyzerFunc) Assess(ctx context.Context, in Input) (Decision, error) { return f(ctx, in) }

func TestOpenAIAnalyzerLogprobs(t *testing.T) {
	// Tokens as Ollama returns them: the value token follows `":`.
	tokens := []map[string]any{
		{"token": `{"`, "logprob": 0.0},
		{"token": "needs", "logprob": 0.0},
		{"token": "_clarification", "logprob": 0.0},
		{"token": `":`, "logprob": 0.0},
		{"token": " false", "logprob": -0.4, "top_logprobs": []map[string]any{
			{"token": " false", "logprob": -0.4},
			{"token": " true", "logprob": -1.1},
			{"token": "false", "logprob": -6.0},
		}},
		{"token": "}", "logprob": 0.0},
	}
	var sawBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sawBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				// Generation stops after the value (max_tokens), so the
				// object is incomplete.
				"message":  map[string]any{"content": `{"needs_clarification": false`},
				"logprobs": map[string]any{"content": tokens},
			}},
		})
	}))
	defer server.Close()

	for _, tc := range []struct {
		threshold float64
		want      bool
	}{{0.5, false}, {0.3, true}} {
		analyzer, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "m", Logprobs: true, Threshold: tc.threshold})
		if err != nil {
			t.Fatal(err)
		}
		decision, err := analyzer.Assess(context.Background(), Input{UserText: "click it", ToolName: "click"})
		if err != nil {
			t.Fatalf("Assess: %v", err)
		}
		if decision.Probability == nil {
			t.Fatalf("missing probability: %+v", decision)
		}
		// P(true) = e^-1.1 / (e^-1.1 + e^-0.4 + e^-6.0) ≈ 0.33
		if p := *decision.Probability; p < 0.32 || p > 0.34 {
			t.Fatalf("probability = %v, want about 0.33", p)
		}
		if decision.NeedsClarification != tc.want {
			t.Fatalf("threshold %v: needs = %v, want %v", tc.threshold, decision.NeedsClarification, tc.want)
		}
		if decision.NeedsClarification && decision.Question == "" {
			t.Fatalf("a clarification needs a question: %+v", decision)
		}
	}
	if sawBody["logprobs"] != true || sawBody["max_tokens"] != float64(logprobsMaxTokens) {
		t.Fatalf("request did not ask for a short answer with logprobs: %#v", sawBody)
	}
}

func TestOpenAIAnalyzerWithoutLogprobsInResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": `{"needs_clarification": true, "question": "Which one?"}`}}},
		})
	}))
	defer server.Close()
	analyzer, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "m", Logprobs: true})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := analyzer.Assess(context.Background(), Input{UserText: "click it", ToolName: "click"})
	if err != nil {
		t.Fatalf("Assess: %v", err)
	}
	if decision.Probability != nil || !decision.NeedsClarification {
		t.Fatalf("without logprobs the generated value decides: %+v", decision)
	}
}

func TestOpenAIAnalyzerRejectsBadThreshold(t *testing.T) {
	for _, threshold := range []float64{-0.1, 1.5} {
		if _, err := NewOpenAI(OpenAIConfig{BaseURL: "http://127.0.0.1:1", Model: "m", Threshold: threshold}); err == nil {
			t.Fatalf("threshold %v accepted", threshold)
		}
	}
}

func TestRulesRespectSpecificToolTargets(t *testing.T) {
	ctx := context.Background()
	specific := []struct {
		text string
		args string
	}{
		{"点击它", `{"target":{"query":"赞同数按钮"}}`},
		{"点击这个", `{"target":{"query":"内容管理子菜单"}}`},
		{"点击它", `{"target":{"element_id":"e99"}}`},
		{"click it", `{"target":{"query":"Issues button"}}`},
	}
	for _, tc := range specific {
		decision, err := (Rules{}).Assess(ctx, Input{
			UserText:  tc.text,
			ToolName:  "click",
			Arguments: json.RawMessage(tc.args),
		})
		if err != nil {
			t.Fatalf("%q: %v", tc.text, err)
		}
		if decision.NeedsClarification {
			t.Fatalf("%q with %s should allow a specific target, got %+v", tc.text, tc.args, decision)
		}
	}
	vague := []struct {
		text string
		args string
	}{
		{"点击它", `{"target":{"query":"按钮"}}`},
		{"点击这个", `{"target":{"query":"当前鼠标位置"}}`},
		{"点击它", `{"target":{"point":{"x":500,"y":500}}}`},
		{"click it", `{"target":{"query":"button"}}`},
	}
	for _, tc := range vague {
		decision, err := (Rules{}).Assess(ctx, Input{
			UserText:  tc.text,
			ToolName:  "click",
			Arguments: json.RawMessage(tc.args),
		})
		if err != nil {
			t.Fatalf("%q: %v", tc.text, err)
		}
		if !decision.NeedsClarification {
			t.Fatalf("%q with %s should still require clarification, got %+v", tc.text, tc.args, decision)
		}
	}
}
