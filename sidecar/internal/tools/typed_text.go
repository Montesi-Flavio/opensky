package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// After typing, the focused field is read back and compared with the text: a
// visible change alone does not tell the right text from a garbled one.

const (
	// readBackTimeout bounds one read of the field.
	readBackTimeout = 800 * time.Millisecond
	// readBackSettle is how long a field that does not show the typed text has
	// to stay unchanged before that counts; readBackMax bounds the whole wait.
	readBackSettle = 600 * time.Millisecond
	readBackMax    = 3 * time.Second
	readBackPoll   = 60 * time.Millisecond
	// readBackSlack is how much text before the typed one is read, too.
	readBackSlack = 64
	// readBackCompare bounds the approximate comparison of long texts.
	readBackCompare = 2000
	readBackExcerpt = 160
)

type typedTextOutcome int

const (
	// typedTextUnknown: the field cannot tell (not readable, protected, emptied
	// by a submit, replaced by another field, ...).
	typedTextUnknown typedTextOutcome = iota
	typedTextMatches
	// typedTextSimilar: there, apart from formatting or small corrections.
	typedTextSimilar
	typedTextDiffers
	// typedTextUnseen: the field reads as it did before.
	typedTextUnseen
)

type typedTextCheck struct {
	outcome typedTextOutcome
	// found is the end of what the field reads, for similar and different text.
	found string
}

// typedTextReader reads the field that text is typed into.
type typedTextReader struct {
	reader   desktop.FocusedTextReader
	window   desktop.WindowInfo
	text     string
	maxChars int
	before   desktop.FocusedText
}

// startTypedTextCheck reads the focused field before text is typed. It returns
// nil when the field cannot be read back.
func startTypedTextCheck(ctx context.Context, env ToolEnv, text string) *typedTextReader {
	reader, ok := env.Desktop.(desktop.FocusedTextReader)
	if !ok || env.SkipReadBack {
		return nil
	}
	window, err := env.Desktop.ActiveWindow(ctx)
	if err != nil {
		return nil
	}
	r := &typedTextReader{
		reader:   reader,
		window:   window,
		text:     text,
		maxChars: utf8.RuneCountInString(text) + readBackSlack,
	}
	before, err := r.read(ctx)
	if err != nil || before.Sensitive {
		return nil
	}
	r.before = before
	return r
}

// focusedElsewhere reports whether the keys would go to a control that takes no
// text although target is a text field: a popup took the focus, or covers it.
func (r *typedTextReader) focusedElsewhere(target *ResolvedTarget) bool {
	if r == nil || target == nil || target.Element == nil || !isTextRole(target.Element.Role) {
		return false
	}
	switch r.before.Role {
	case "button", "splitbutton", "checkbox", "radiobutton", "link", "list", "listitem", "tree", "treeitem",
		"menu", "menuitem", "tab", "tabitem", "slider", "image":
		return true
	}
	return false
}

func (r *typedTextReader) read(ctx context.Context) (desktop.FocusedText, error) {
	ctx, cancel := context.WithTimeout(ctx, readBackTimeout)
	defer cancel()
	return r.reader.ReadFocusedText(ctx, r.window, r.maxChars)
}

// check reads the field until it shows the typed text or stops changing.
func (r *typedTextReader) check(ctx context.Context) typedTextCheck {
	started := time.Now()
	lastChange := started
	last := r.before.Text
	for {
		after, err := r.read(ctx)
		if err != nil {
			return typedTextCheck{}
		}
		result := compareTypedText(r.before, after, r.text)
		if result.outcome == typedTextMatches || after.Sensitive {
			return result
		}
		now := time.Now()
		if after.Text != last {
			last, lastChange = after.Text, now
		}
		if now.Sub(lastChange) >= readBackSettle || now.Sub(started) >= readBackMax {
			return result
		}
		if err := sleepContext(ctx, readBackPoll); err != nil {
			return typedTextCheck{}
		}
	}
}

func compareTypedText(before, after desktop.FocusedText, typed string) typedTextCheck {
	want := foldTypedText(typed)
	got := foldTypedText(after.Text)
	if want != "" && !after.Sensitive && before.Text == after.Text && isTextRole(after.Role) &&
		!strings.Contains(got, want) && !strings.ContainsAny(typed, "\t\r\n") {
		return typedTextCheck{outcome: typedTextUnseen}
	}
	if want == "" || got == "" || after.Sensitive || before.Text == after.Text {
		return typedTextCheck{}
	}
	if strings.Contains(got, want) {
		return typedTextCheck{outcome: typedTextMatches}
	}

	// From here on the field must be known to be the one typed into.
	switch after.Role {
	case "textfield", "document", "combobox":
	default:
		return typedTextCheck{}
	}
	if before.Role != after.Role || before.Rect.X != after.Rect.X {
		return typedTextCheck{}
	}
	if strings.Contains(typed, "\t") {
		return typedTextCheck{} // Tab may have moved on to another field.
	}
	if lines := strings.FieldsFunc(typed, isLineBreak); strings.ContainsFunc(typed, isLineBreak) && len(lines) > 0 &&
		utf8.RuneCountInString(got) <= utf8.RuneCountInString(foldTypedText(lines[len(lines)-1])) {
		return typedTextCheck{} // Enter may have submitted the lines before.
	}

	check := typedTextCheck{outcome: typedTextDiffers, found: lastRunes(strings.TrimSpace(after.Text), readBackExcerpt)}
	wantLetters, gotLetters := lettersAndDigits(want), lettersAndDigits(got)
	if len(wantLetters) > readBackCompare {
		wantLetters = wantLetters[len(wantLetters)-readBackCompare:]
	}
	if len(wantLetters) > 0 && substringDistance(wantLetters, gotLetters) <= len(wantLetters)/10 {
		check.outcome = typedTextSimilar
	}
	return check
}

// apply turns the check into what the model and the journal see.
func (c typedTextCheck) apply(result *ToolResult) {
	if !result.OK {
		return
	}
	switch c.outcome {
	case typedTextMatches:
		result.Verdict = &verify.Verdict{
			Kind:       verify.VerdictConfirmed,
			Source:     "readback",
			Reason:     "The field was read back and contains the typed text.",
			Confidence: 0.98,
		}
	case typedTextSimilar:
		result.Text += fmt.Sprintf(" The field shows the text with small differences; it now ends with %q.", c.found)
	case typedTextUnseen:
		result.Text += " The field reads the same as before, so the text may not have arrived: look for it in the frame before saying that it is written."
		result.Verdict = &verify.Verdict{
			Kind:       verify.VerdictUncertain,
			Source:     "readback",
			Reason:     "The field was read back and did not change.",
			Confidence: 0.5,
		}
	case typedTextDiffers:
		result.OK = false
		result.Status = StatusFailed
		result.TextMismatch = true
		result.Error = fmt.Sprintf(
			"typed text check failed: the keys were sent, but the field does not contain the text; it now ends with %q. "+
				"Do not type the text again on top of it and do not report success: observe, remove the wrong text, then type it once more. "+
				"If it fails again, tell the user.",
			c.found,
		)
		result.Verdict = &verify.Verdict{
			Kind:       verify.VerdictContradicted,
			Source:     "readback",
			Reason:     "The field was read back and does not contain the typed text.",
			Confidence: 0.9,
		}
	}
}

func isLineBreak(r rune) bool { return r == '\n' || r == '\r' }

// foldTypedText drops what applications change on their own: white space
// (indentation, wrapping), invisible characters and typographic punctuation.
func foldTypedText(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch r {
		case '\u2018', '\u2019', '\u2032':
			out.WriteByte('\'')
		case '\u201c', '\u201d', '\u2033':
			out.WriteByte('"')
		case '\u2013', '\u2014', '\u2212':
			out.WriteByte('-')
		case '\u2026':
			out.WriteString("...")
		case '\ufffc':
		default:
			if !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r) {
				out.WriteRune(r)
			}
		}
	}
	return out.String()
}

func lettersAndDigits(s string) []rune {
	var out []rune
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToLower(r))
		}
	}
	return out
}

// substringDistance is the edit distance between want and the part of got that
// is closest to it.
func substringDistance(want, got []rune) int {
	row := make([]int, len(got)+1) // got may be skipped up to any position
	for i, w := range want {
		diagonal := row[0]
		row[0] = i + 1
		for j, g := range got {
			cost := diagonal
			if w != g {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j]+1, diagonal+1)
		}
	}
	best := row[0]
	for _, distance := range row {
		best = min(best, distance)
	}
	return best
}

func lastRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return "…" + string(runes[len(runes)-limit:])
}
