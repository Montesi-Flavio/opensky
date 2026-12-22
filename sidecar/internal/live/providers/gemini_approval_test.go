package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// geminiApprovalFixture is a session with a fake server; send plays a server
// message and results holds the call ids of the tool responses it received.
type geminiApprovalFixture struct {
	session *geminiSession
	send    func(map[string]any)
	events  chan live.Event
	results chan string
}

func newGeminiApprovalFixture(t *testing.T) geminiApprovalFixture {
	t.Helper()
	outgoing := make(chan map[string]any, 16)
	results := make(chan string, 16)
	stop := make(chan struct{})
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		go func() {
			for {
				select {
				case msg := <-outgoing:
					_ = conn.WriteJSON(msg)
				case <-stop:
					return
				}
			}
		}()
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg struct {
				ToolResponse struct {
					FunctionResponses []struct {
						ID string `json:"id"`
					} `json:"functionResponses"`
				} `json:"toolResponse"`
			}
			if json.Unmarshal(data, &msg) == nil {
				for _, response := range msg.ToolResponse.FunctionResponses {
					results <- response.ID
				}
			}
		}
	}))
	events := make(chan live.Event, 32)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		BaseURL: "ws" + strings.TrimPrefix(server.URL, "http"),
		APIKey:  "k",
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close(context.Background())
		close(stop)
		server.Close()
	})
	return geminiApprovalFixture{
		session: session.(*geminiSession),
		send:    func(msg map[string]any) { outgoing <- msg },
		events:  events,
		results: results,
	}
}

func (f geminiApprovalFixture) next(t *testing.T, eventType string) live.Event {
	t.Helper()
	select {
	case ev := <-f.events:
		if ev.Type != eventType {
			t.Fatalf("event = %+v, want %s", ev, eventType)
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s event", eventType)
	}
	return live.Event{}
}

func (f geminiApprovalFixture) quiet(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case ev := <-f.events:
		t.Fatalf("unexpected event %+v", ev)
	case <-time.After(wait):
	}
}

func heard(text string) map[string]any {
	return map[string]any{"serverContent": map[string]any{"inputTranscription": map[string]any{"text": text}}}
}

func pressCall(id string) map[string]any {
	return map[string]any{"toolCall": map[string]any{"functionCalls": []map[string]any{
		{"id": id, "name": "press", "args": map[string]any{"keys": []string{"backspace"}}},
	}}}
}

func TestGeminiSpokenAnswerBecomesFinalDuringApproval(t *testing.T) {
	t.Parallel()
	f := newGeminiApprovalFixture(t)
	f.send(heard("Cancella tutto."))
	f.next(t, live.EventInputTranscript)
	f.send(pressCall("c1"))
	f.next(t, live.EventToolCall)
	f.session.SetApprovalPending(true)
	time.Sleep(geminiAnswerGuard + 50*time.Millisecond)

	f.send(heard(" Con"))
	f.next(t, live.EventInputTranscript)
	f.send(heard("ferma."))
	f.next(t, live.EventInputTranscript)
	if ev := f.next(t, live.EventInputTranscript); !ev.Final || ev.Text != "Conferma." {
		t.Fatalf("answer = %+v, want a final \"Conferma.\"", ev)
	}

	f.session.ApprovalAnswered()
	f.session.SetApprovalPending(false)
	f.send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
	if ev := f.next(t, live.EventInputTranscript); !ev.Final || ev.Text != "Cancella tutto." {
		t.Fatalf("turn transcript = %+v, want the request without the answer", ev)
	}
	f.next(t, live.EventTurnEnd)
}

func TestGeminiEarlierSpeechDoesNotAnswerAnApproval(t *testing.T) {
	t.Parallel()
	f := newGeminiApprovalFixture(t)
	f.send(heard("Sì."))
	f.next(t, live.EventInputTranscript)
	f.session.SetApprovalPending(true)
	// Transcribed right after the request, so spoken before it.
	f.send(heard(" Sì."))
	f.next(t, live.EventInputTranscript)
	f.send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
	f.next(t, live.EventTurnEnd)
	f.quiet(t, geminiAnswerPause+300*time.Millisecond)
}

func TestGeminiAnswerSurvivesTheServerCancellingTheCall(t *testing.T) {
	t.Parallel()
	f := newGeminiApprovalFixture(t)
	f.send(pressCall("c1"))
	f.next(t, live.EventToolCall)
	f.session.SetApprovalPending(true)
	f.send(map[string]any{"toolCallCancellation": map[string]any{"ids": []string{"c1"}}})
	f.quiet(t, 200*time.Millisecond)
	f.session.ApprovalAnswered()
	// The model asks for the same action again: the running call answers it.
	f.send(pressCall("c2"))
	f.quiet(t, geminiCancelGrace+300*time.Millisecond)
	if err := f.session.SendToolResult(context.Background(), live.ToolResult{CallID: "c1", Name: "press", OK: true, Output: "ok"}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}
	if id := <-f.results; id != "c2" {
		t.Fatalf("result sent for %q, want c2", id)
	}
	f.session.SetApprovalPending(false)
	f.send(pressCall("c3"))
	f.next(t, live.EventToolCall)
}

func TestGeminiCancelsAnUnansweredCall(t *testing.T) {
	t.Parallel()
	f := newGeminiApprovalFixture(t)
	f.send(pressCall("c1"))
	f.next(t, live.EventToolCall)
	f.session.SetApprovalPending(true)
	f.send(map[string]any{"toolCallCancellation": map[string]any{"ids": []string{"c1"}}})
	if ev := f.next(t, live.EventToolCancelled); len(ev.CallIDs) != 1 || ev.CallIDs[0] != "c1" {
		t.Fatalf("cancelled = %+v", ev)
	}
}
