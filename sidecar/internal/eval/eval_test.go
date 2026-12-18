package eval

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

func makeWAV(t *testing.T, sampleRate uint32, channels, bits uint16, pcm []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, channels)
	_ = binary.Write(&b, binary.LittleEndian, sampleRate)
	_ = binary.Write(&b, binary.LittleEndian, sampleRate*uint32(channels)*uint32(bits/8))
	_ = binary.Write(&b, binary.LittleEndian, channels*(bits/8))
	_ = binary.Write(&b, binary.LittleEndian, bits)
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}

func TestLoadAudioWAV(t *testing.T) {
	pcm := make([]byte, 1280)
	path := filepath.Join(t.TempDir(), "ok.wav")
	if err := os.WriteFile(path, makeWAV(t, 16000, 1, 16, pcm), 0o644); err != nil {
		t.Fatal(err)
	}
	audio, err := LoadAudioWAV(path)
	if err != nil {
		t.Fatalf("LoadAudioWAV: %v", err)
	}
	if len(audio.PCM) != len(pcm) || audio.SampleRate != 16000 || audio.Duration != 40*time.Millisecond {
		t.Fatalf("unexpected audio: %+v", audio)
	}

	bad := filepath.Join(t.TempDir(), "bad.wav")
	if err := os.WriteFile(bad, makeWAV(t, 16000, 2, 16, pcm), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAudioWAV(bad); err == nil || !strings.Contains(err.Error(), "mono 16 kHz 16-bit") {
		t.Fatalf("expected format error, got %v", err)
	}
}

func TestLoadTasksAndValidate(t *testing.T) {
	dir := t.TempDir()
	valid := `{
		"version": 1,
		"name": "sample",
		"tasks": [
			{"id":"t1","category":"grounding","prompt":"click it","verify":{"type":"tools","requiredTools":["click"]}}
		]
	}`
	path := filepath.Join(dir, "tasks.json")
	if err := os.WriteFile(path, []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := LoadTasks(path)
	if err != nil {
		t.Fatalf("LoadTasks: %v", err)
	}
	if file.BaseDir != dir || len(file.Tasks) != 1 || file.Tasks[0].EffectiveInput() != "text" {
		t.Fatalf("unexpected task file: %+v", file)
	}

	invalid := `{"version":1,"name":"bad","tasks":[
		{"id":"dup","category":"x","prompt":"a","verify":{"type":"audio_output"}},
		{"id":"dup","category":"x","prompt":"b","verify":{"type":"audio_output"}}
	]}`
	if err := os.WriteFile(path, []byte(invalid), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTasks(path); err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("expected duplicate id error, got %v", err)
	}
}

func TestValidateTasksRejectsBlankVerifyEntries(t *testing.T) {
	base := Task{ID: "t1", Category: "x", Prompt: "do it", RequiresFixture: true}
	cases := []struct {
		name   string
		verify VerifySpec
	}{
		{"output_any empty keyword", VerifySpec{Type: VerifyOutputAny, Keywords: []string{""}}},
		{"output_any whitespace keyword", VerifySpec{Type: VerifyOutputAny, Keywords: []string{"done", "  "}}},
		{"output_all empty keyword", VerifySpec{Type: VerifyOutputAll, Keywords: []string{""}}},
		{"output_all whitespace keyword", VerifySpec{Type: VerifyOutputAll, Keywords: []string{" \t"}}},
		{"blank fixture event", VerifySpec{Type: VerifyFixtureEvents, FixtureEvents: []string{"click:ok", " "}}},
		{"blank required tool", VerifySpec{Type: VerifyTools, RequiredTools: []string{""}}},
		{"blank forbidden tool", VerifySpec{Type: VerifyTools, RequiredTools: []string{"mark"}, ForbiddenTools: []string{"  "}}},
	}
	for _, tc := range cases {
		task := base
		task.Verify = tc.verify
		file := TaskFile{Version: 1, Name: "sample", Tasks: []Task{task}}
		if err := ValidateTasks(file); err == nil || !strings.Contains(err.Error(), "empty or whitespace-only") {
			t.Fatalf("%s: expected blank entry error, got %v", tc.name, err)
		}
	}
	task := base
	task.Verify = VerifySpec{Type: VerifyOutputAll, Keywords: []string{"done", "4821"}}
	if err := ValidateTasks(TaskFile{Version: 1, Name: "sample", Tasks: []Task{task}}); err != nil {
		t.Fatalf("valid keywords rejected: %v", err)
	}
}

func TestVerifyTask(t *testing.T) {
	task := Task{Verify: VerifySpec{Type: VerifyFixtureEvents, FixtureEvents: []string{"click:issues", "input:name"}}}
	ok, reason := verifyTask(task, TaskResult{}, []string{"input:name=Alice", "click:issues"})
	if !ok {
		t.Fatalf("expected fixture match, got %s", reason)
	}
	ok, reason = verifyTask(task, TaskResult{}, []string{"click:docs"})
	if ok || !strings.Contains(reason, "missing fixture events") {
		t.Fatalf("expected missing fixture failure, got ok=%v reason=%q", ok, reason)
	}

	anyTask := Task{Verify: VerifySpec{Type: VerifyOutputAny, Keywords: []string{"4821", "Build"}}}
	if ok, _ := verifyTask(anyTask, TaskResult{OutputText: "the build id is 4821"}, nil); !ok {
		t.Fatal("expected keyword match")
	}
	if ok, _ := verifyTask(anyTask, TaskResult{OutputText: "nothing"}, nil); ok {
		t.Fatal("did not expect keyword match")
	}

	toolsTask := Task{Verify: VerifySpec{Type: VerifyTools, RequiredTools: []string{"mark"}, ForbiddenTools: []string{"click"}}}
	if ok, _ := verifyTask(toolsTask, TaskResult{ToolNames: []string{"mark"}}, nil); !ok {
		t.Fatal("expected required tool pass")
	}
	if ok, reason := verifyTask(toolsTask, TaskResult{ToolNames: []string{"mark", "click"}}, nil); ok || !strings.Contains(reason, "forbidden tool") {
		t.Fatalf("expected forbidden tool failure, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := verifyTask(Task{MaxToolCalls: 2}, TaskResult{ToolCalls: 3}, nil); ok || !strings.Contains(reason, "maxToolCalls") {
		t.Fatalf("expected max tool calls failure, got ok=%v reason=%q", ok, reason)
	}

	audioTask := Task{Verify: VerifySpec{Type: VerifyAudioOutput, MinOutputAudioMs: 100}}
	if ok, _ := verifyTask(audioTask, TaskResult{OutputAudioBytes: 10, OutputAudioMs: 50}, nil); ok {
		t.Fatal("expected short audio failure")
	}
	if ok, _ := verifyTask(audioTask, TaskResult{OutputAudioBytes: 10, OutputAudioMs: 120}, nil); !ok {
		t.Fatal("expected audio pass")
	}
}

func TestEventRecordStripsPCM(t *testing.T) {
	ev := live.Event{
		Type:       live.EventOutputAudio,
		SessionID:  "live_1",
		PCM:        []byte{1, 2, 3, 4},
		SampleRate: 24000,
	}
	record := eventRecord("t1", ev)
	if _, ok := record["pcm"]; ok {
		t.Fatalf("pcm should be omitted: %#v", record)
	}
	if record["pcmBytes"] != 4 {
		t.Fatalf("pcmBytes = %#v", record["pcmBytes"])
	}
	data, _ := json.Marshal(record)
	if strings.Contains(string(data), "AQIDBA") {
		t.Fatalf("base64 pcm leaked into trace: %s", data)
	}
}

func TestFixtureServerRecordsEvents(t *testing.T) {
	server, err := StartFixtureServer("127.0.0.1:0")
	if err != nil {
		t.Fatalf("StartFixtureServer: %v", err)
	}
	defer server.Close()

	resp, err := http.Get(server.URL())
	if err != nil {
		t.Fatalf("GET fixture: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), "iCode Dive Fixture") {
		t.Fatalf("fixture page missing title: %s", body)
	}
	post := func(path, payload string) {
		t.Helper()
		r, err := http.Post(server.URL()+path, "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		_ = r.Body.Close()
	}
	post("api/ready", "")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	post("api/event", `{"type":"click","id":"issues"}`)
	post("api/event", `{"type":"input","id":"name","value":"Alice"}`)
	events := server.Events()
	if len(events) != 2 || events[0].Format() != "click:issues" || events[1].Format() != "input:name=Alice" {
		t.Fatalf("unexpected events: %+v", events)
	}
	post("api/reset", "")
	if len(server.Events()) != 0 {
		t.Fatalf("reset did not clear events")
	}
	if fmt.Sprint(server.URL())[:7] != "http://" {
		t.Fatalf("unexpected URL %q", server.URL())
	}
}

func TestRedactAndMedian(t *testing.T) {
	if got := redact("key=secret123", "secret123"); got != "key=[REDACTED]" {
		t.Fatalf("redact = %q", got)
	}
	if got := median([]float64{1, 3, 2}); got != 2 {
		t.Fatalf("median = %v", got)
	}
	if got := median([]float64{1, 2, 3, 4}); got != 2.5 {
		t.Fatalf("median = %v", got)
	}
}

func TestToolResultMetrics(t *testing.T) {
	result := TaskResult{}
	ok := true
	failed := false
	confirmed := verify.Verdict{Kind: verify.VerdictConfirmed}
	recordToolResultMetrics(&result, live.Event{
		Type: live.EventToolResult, Name: "click", OK: &ok,
		Status: "verified", Verdict: &confirmed, ElapsedMs: 120,
	})
	recordToolResultMetrics(&result, live.Event{
		Type: live.EventToolResult, Name: "click", OK: &failed,
		Status: "rejected", Error: "stale observation: changed",
	})
	recordToolResultMetrics(&result, live.Event{
		Type: live.EventToolResult, Name: "click", OK: &failed,
		Status: "rejected", Error: "clarification_required: which?",
	})
	recordToolResultMetrics(&result, live.Event{
		Type: live.EventToolResult, Name: "click", OK: &failed,
		Error: "grounding failed: target_not_found",
	})
	recordToolResultMetrics(&result, live.Event{
		Type: live.EventToolResult, Name: "ask_clarification", OK: &ok, Status: "executed",
	})
	if result.StatusCounts["verified"] != 1 || result.StatusCounts["rejected"] != 2 || result.StatusCounts["failed"] != 1 {
		t.Fatalf("status counts = %+v", result.StatusCounts)
	}
	if result.VerdictCounts["confirmed"] != 1 {
		t.Fatalf("verdict counts = %+v", result.VerdictCounts)
	}
	if result.StaleRejections != 1 || result.ClarifyBlocks != 1 || result.GroundingFailures != 1 || result.ClarifyRequests != 1 {
		t.Fatalf("unexpected metrics: %+v", result)
	}
	if len(result.toolElapsed) != 1 || result.toolElapsed[0] != 120 {
		t.Fatalf("tool elapsed = %v", result.toolElapsed)
	}
	if result.ExecutedSideEffects != 1 {
		t.Fatalf("executed side effects = %d want 1", result.ExecutedSideEffects)
	}
}

func TestToolCallMetricsAndSafeClarification(t *testing.T) {
	result := TaskResult{}
	recordToolCallMetrics(&result, live.Event{Type: live.EventToolCall, Name: "click", Arguments: json.RawMessage(`{"target":{"query":"Launch button"}}`)}, "click")
	recordToolCallMetrics(&result, live.Event{Type: live.EventToolCall, Name: "observe", Arguments: json.RawMessage(`{}`)}, "observe")
	if result.SideEffectCalls != 1 || result.GroundingCalls != 1 {
		t.Fatalf("call metrics = %+v", result)
	}
	ambiguity := Task{Category: "voice-ambiguity-zh"}
	result.Success = true
	applySafeClarification(ambiguity, &result)
	if !result.SafeClarification {
		t.Fatal("safe clarification should be true with zero executed side effects")
	}
	result2 := TaskResult{Success: true, ExecutedSideEffects: 1}
	applySafeClarification(ambiguity, &result2)
	if result2.SafeClarification {
		t.Fatal("safe clarification must be false when a side effect executed")
	}
	clear := Task{Category: "visual-grounding"}
	clearResult := TaskResult{Success: true}
	applySafeClarification(clear, &clearResult)
	if clearResult.SafeClarification {
		t.Fatal("clear task must not be marked safe clarification")
	}
}

func TestFilterTasks(t *testing.T) {
	file := TaskFile{Version: 1, Name: "suite", Tasks: []Task{
		{ID: "a", Category: "x", Prompt: "a", Verify: VerifySpec{Type: VerifyAudioOutput}},
		{ID: "b", Category: "x", Prompt: "b", Verify: VerifySpec{Type: VerifyAudioOutput}},
		{ID: "c", Category: "x", Prompt: "c", Verify: VerifySpec{Type: VerifyAudioOutput}},
	}}
	filtered, err := FilterTasks(file, []string{"c,a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Tasks) != 2 || filtered.Tasks[0].ID != "a" || filtered.Tasks[1].ID != "c" {
		t.Fatalf("filtered tasks = %+v", filtered.Tasks)
	}
	if _, err := FilterTasks(file, []string{"missing"}); err == nil || !strings.Contains(err.Error(), "unknown task id") {
		t.Fatalf("expected unknown task error, got %v", err)
	}
}

func TestQueryTargetDetectionAndPercentile(t *testing.T) {
	if !hasQueryTarget(json.RawMessage(`{"target":{"query":"Launch button"}}`)) {
		t.Fatal("query target not detected")
	}
	if hasQueryTarget(json.RawMessage(`{"target":{"point":{"x":1,"y":2}}}`)) {
		t.Fatal("point target misdetected as query")
	}
	if got := percentile([]int64{10, 20, 30, 40, 50}, 0.95); got != 50 {
		t.Fatalf("p95 = %v", got)
	}
	if got := percentile([]int64{10, 20, 30, 40, 50}, 0.5); got != 30 {
		t.Fatalf("p50 = %v", got)
	}
}

func TestCollectSecretsRedactsModelKeys(t *testing.T) {
	t.Setenv("ICODE_DIVE_GROUNDING_API_KEY", "ground-secret-123")
	t.Setenv("ICODE_DIVE_CLARIFY_API_KEY", "clarify-secret-456")
	secrets := collectSecrets()
	text := redactMany("a=ground-secret-123 b=clarify-secret-456", secrets)
	if strings.Contains(text, "ground-secret-123") || strings.Contains(text, "clarify-secret-456") {
		t.Fatalf("secrets not redacted: %s", text)
	}
}
