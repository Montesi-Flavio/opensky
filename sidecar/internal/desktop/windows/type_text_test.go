//go:build windows

package windows

import (
	"testing"
	"unsafe"
)

func keyEvents(stroke keystroke) []keybdInput {
	events := make([]keybdInput, len(stroke.inputs))
	for i := range stroke.inputs {
		events[i] = *(*keybdInput)(unsafe.Pointer(&stroke.inputs[i].Mi))
	}
	return events
}

func TestKeystrokeForUsesRealKeysWhenTheLayoutHasThem(t *testing.T) {
	lookup := func(unit uint16) (layoutKey, bool) {
		switch unit {
		case 'a':
			return layoutKey{vk: 'A', scan: 0x1E}, true
		case 'A':
			return layoutKey{vk: 'A', scan: 0x1E, shift: true}, true
		}
		return layoutKey{}, false
	}
	tests := []struct {
		name   string
		unit   uint16
		packet bool
		want   []keybdInput
	}{
		{"plain", 'a', false, []keybdInput{{Vk: 'A', Scan: 0x1E}, {Vk: 'A', Scan: 0x1E, Flags: keyEventKeyUp}}},
		{"shifted", 'A', false, []keybdInput{
			{Vk: vkShift},
			{Vk: 'A', Scan: 0x1E},
			{Vk: 'A', Scan: 0x1E, Flags: keyEventKeyUp},
			{Vk: vkShift, Flags: keyEventKeyUp},
		}},
		{"newline", '\n', false, []keybdInput{{Vk: vkReturn}, {Vk: vkReturn, Flags: keyEventKeyUp}}},
		{"not on the layout", 0x6F22, true, []keybdInput{
			{Scan: 0x6F22, Flags: keyEventUnicode},
			{Scan: 0x6F22, Flags: keyEventUnicode | keyEventKeyUp},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stroke := keystrokeFor(tt.unit, lookup)
			if stroke.packet != tt.packet {
				t.Fatalf("packet = %v, want %v", stroke.packet, tt.packet)
			}
			got := keyEvents(stroke)
			if len(got) != len(tt.want) {
				t.Fatalf("events = %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("event %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestLookupLayoutKeyOnTheCurrentLayout(t *testing.T) {
	layout, _, _ := procGetKeyboardLayout.Call(0)
	lower, ok := lookupLayoutKey('a', layout)
	if !ok {
		t.Skipf("layout %#x has no Latin letters", layout)
	}
	upper, ok := lookupLayoutKey('A', layout)
	if !ok || lower.shift || !upper.shift || lower.vk != upper.vk {
		t.Fatalf("a = %+v, A = %+v (%v)", lower, upper, ok)
	}
	for _, unit := range []uint16{'\t', 0x7F, 0x6F22, 0xD83D} {
		if key, ok := lookupLayoutKey(unit, layout); ok {
			t.Errorf("lookupLayoutKey(%#x) = %+v, want none", unit, key)
		}
	}
	direct := 0
	const sample = "Riassunto ultime email: Tra i messaggi recenti ci sono comunicazioni."
	for _, r := range sample {
		if _, ok := lookupLayoutKey(uint16(r), layout); ok {
			direct++
		} else {
			t.Logf("no key for %q", r)
		}
	}
	t.Logf("layout %#x: %d of %d characters have a key", layout, direct, len(sample))
}

func TestLayoutComposesForInputMethodLanguages(t *testing.T) {
	for layout, want := range map[uintptr]bool{
		0x04100410: false, // Italian
		0x04090409: false, // US English
		0x08040804: true,  // Chinese
		0x04110411: true,  // Japanese
		0x04120412: true,  // Korean
	} {
		if got := layoutComposes(layout); got != want {
			t.Errorf("layoutComposes(%#x) = %v, want %v", layout, got, want)
		}
	}
}

func TestGUIThreadInfoSize(t *testing.T) {
	if size := unsafe.Sizeof(guiThreadInfo{}); size != 72 {
		t.Fatalf("GUITHREADINFO size = %d, want 72", size)
	}
}
