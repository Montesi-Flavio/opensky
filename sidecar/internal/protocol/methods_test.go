package protocol

import "testing"

func TestMethodsAreUniqueAndComplete(t *testing.T) {
	seen := make(map[MethodName]bool, len(Methods))
	for _, method := range Methods {
		if method.Name == "" {
			t.Fatal("method name is empty")
		}
		if seen[method.Name] {
			t.Fatalf("duplicate method %q", method.Name)
		}
		seen[method.Name] = true
		if method.Kind != KindRequest && method.Kind != KindNotification {
			t.Fatalf("method %s has invalid kind %q", method.Name, method.Kind)
		}
		if method.Params == nil {
			t.Fatalf("method %s has no params type", method.Name)
		}
		if method.Result == nil {
			t.Fatalf("method %s has no result type", method.Name)
		}
	}
	if len(Methods) != 23 {
		t.Fatalf("method count = %d, want 23", len(Methods))
	}
	if ProtocolVersion <= 0 {
		t.Fatal("ProtocolVersion must be positive")
	}
	if EventLiveEvent != "live.event" {
		t.Fatalf("EventLiveEvent = %q", EventLiveEvent)
	}
}
