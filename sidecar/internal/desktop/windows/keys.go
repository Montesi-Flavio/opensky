package windows

import (
	"errors"
	"fmt"
	"strings"
)

type virtualKey struct {
	Code     uint16
	Extended bool
}

var keyTable = map[string]virtualKey{
	"ctrl":        {Code: 0x11},
	"control":     {Code: 0x11},
	"shift":       {Code: 0x10},
	"alt":         {Code: 0x12},
	"win":         {Code: 0x5B, Extended: true},
	"lwin":        {Code: 0x5B, Extended: true},
	"rwin":        {Code: 0x5C, Extended: true},
	"enter":       {Code: 0x0D},
	"return":      {Code: 0x0D},
	"esc":         {Code: 0x1B},
	"escape":      {Code: 0x1B},
	"tab":         {Code: 0x09},
	"space":       {Code: 0x20},
	"spacebar":    {Code: 0x20},
	"backspace":   {Code: 0x08},
	"back":        {Code: 0x08},
	"delete":      {Code: 0x2E, Extended: true},
	"del":         {Code: 0x2E, Extended: true},
	"insert":      {Code: 0x2D, Extended: true},
	"ins":         {Code: 0x2D, Extended: true},
	"home":        {Code: 0x24, Extended: true},
	"end":         {Code: 0x23, Extended: true},
	"pageup":      {Code: 0x21, Extended: true},
	"pgup":        {Code: 0x21, Extended: true},
	"pagedown":    {Code: 0x22, Extended: true},
	"pgdn":        {Code: 0x22, Extended: true},
	"up":          {Code: 0x26, Extended: true},
	"down":        {Code: 0x28, Extended: true},
	"left":        {Code: 0x25, Extended: true},
	"right":       {Code: 0x27, Extended: true},
	"capslock":    {Code: 0x14},
	"printscreen": {Code: 0x2C, Extended: true},
}

func init() {
	for i := 1; i <= 12; i++ {
		keyTable[fmt.Sprintf("f%d", i)] = virtualKey{Code: uint16(0x6F + i)}
	}
}

func normalizeKeyName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// normalizeNewlines turns Windows line endings into one newline, so that each
// line break in typed text presses Enter once.
func normalizeNewlines(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func lookupKey(name string) (virtualKey, error) {
	normalized := normalizeKeyName(name)
	if normalized == "" {
		return virtualKey{}, errors.New("key name is empty")
	}
	if vk, ok := keyTable[normalized]; ok {
		return vk, nil
	}
	if len(normalized) == 1 {
		ch := normalized[0]
		switch {
		case ch >= 'a' && ch <= 'z':
			return virtualKey{Code: uint16(ch - 'a' + 'A')}, nil
		case ch >= '0' && ch <= '9':
			return virtualKey{Code: uint16(ch)}, nil
		}
	}
	return virtualKey{}, fmt.Errorf("unsupported key %q", name)
}
