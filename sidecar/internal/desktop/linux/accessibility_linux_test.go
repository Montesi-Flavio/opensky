//go:build linux

package linux

import "testing"

func atspiTestStates(bits ...uint) []uint32 {
	states := make([]uint32, 2)
	for _, bit := range bits {
		states[bit/32] |= 1 << (bit % 32)
	}
	return states
}

func TestATSPIElementRole(t *testing.T) {
	tests := []struct {
		name   string
		role   string
		states []uint32
		want   string
	}{
		{name: "button", role: "push button", want: "button"},
		{name: "single line entry", role: "text", states: atspiTestStates(atspiStateEditable, atspiStateSingleLine), want: "textfield"},
		{name: "multi line text", role: "text", states: atspiTestStates(atspiStateEditable, atspiStateMultiLine), want: "textarea"},
		{name: "editable text without line state", role: "text", states: atspiTestStates(atspiStateEditable), want: "textfield"},
		{name: "static text", role: "text", want: ""},
		{name: "password", role: "password text", states: atspiTestStates(atspiStateEditable), want: "textfield"},
		{name: "entry alias", role: "entry", want: "textfield"},
		{name: "menu container", role: "menu", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := atspiElementRole(tc.role, tc.states); got != tc.want {
				t.Fatalf("atspiElementRole(%q) = %q, want %q", tc.role, got, tc.want)
			}
		})
	}
}
