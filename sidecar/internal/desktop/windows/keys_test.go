package windows

import "testing"

func TestLookupKey(t *testing.T) {
	tests := []struct {
		name     string
		code     uint16
		extended bool
	}{
		{"ctrl", 0x11, false},
		{"CONTROL", 0x11, false},
		{"return", 0x0D, false},
		{"esc", 0x1B, false},
		{"a", 0x41, false},
		{"Z", 0x5A, false},
		{"7", 0x37, false},
		{"f1", 0x70, false},
		{"f12", 0x7B, false},
		{"delete", 0x2E, true},
		{"left", 0x25, true},
		{"win", 0x5B, true},
	}
	for _, tt := range tests {
		vk, err := lookupKey(tt.name)
		if err != nil {
			t.Errorf("lookupKey(%q): %v", tt.name, err)
			continue
		}
		if vk.Code != tt.code || vk.Extended != tt.extended {
			t.Errorf("lookupKey(%q) = %+v, want code=%#x extended=%v", tt.name, vk, tt.code, tt.extended)
		}
	}

	if _, err := lookupKey(""); err == nil {
		t.Error("expected error for empty key")
	}
	if _, err := lookupKey("   "); err == nil {
		t.Error("expected error for blank key")
	}
	if _, err := lookupKey("unknown-key"); err == nil {
		t.Error("expected error for unknown key")
	}
}

func TestNormalizeNewlines(t *testing.T) {
	cases := map[string]string{
		"a\r\nb":     "a\nb",
		"a\nb":       "a\nb",
		"a\rb":       "a\rb",
		"a\r\n\r\nb": "a\n\nb",
	}
	for in, want := range cases {
		if got := normalizeNewlines(in); got != want {
			t.Errorf("normalizeNewlines(%q) = %q, want %q", in, got, want)
		}
	}
}
