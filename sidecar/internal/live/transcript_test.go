package live

import (
	"slices"
	"testing"
)

func recordTranscript(steps func(r *transcriptRecorder)) []string {
	var lines []string
	r := newTranscriptRecorder(func(kind, _, text string) {
		lines = append(lines, kind+": "+text)
	})
	steps(r)
	return lines
}

func heard(delta string) Event  { return Event{Type: EventInputTranscript, Delta: delta} }
func spoken(delta string) Event { return Event{Type: EventOutputText, Delta: delta} }
func heardFinal(text string) Event {
	return Event{Type: EventInputTranscript, Text: text, Final: true}
}
func spokenFinal(text string) Event {
	return Event{Type: EventOutputText, Text: text, Final: true}
}

func TestTranscriptRecorder(t *testing.T) {
	call := Event{Type: EventToolCall, CallID: "c1", Name: "open_app"}
	end := Event{Type: EventTurnEnd}
	cases := []struct {
		name  string
		steps func(r *transcriptRecorder)
		want  []string
	}{
		{
			name: "speech is written before the action it asked for, once",
			steps: func(r *transcriptRecorder) {
				for _, ev := range []Event{
					heard("apri il blocco"), heard(" note"), spoken("Lo apro."), call,
					spoken(" Fatto."), heardFinal("apri il blocco note"), spokenFinal("Lo apro. Fatto."), end,
				} {
					r.record(ev)
				}
			},
			want: []string{"user_text: apri il blocco note", "assistant_text: Lo apro.", "assistant_text: Fatto."},
		},
		{
			name: "a session that ends before the turn keeps the request",
			steps: func(r *transcriptRecorder) {
				r.record(heard("chiudi"))
				r.flush("")
			},
			want: []string{"user_text: chiudi"},
		},
		{
			name: "a chunk cut inside a word",
			steps: func(r *transcriptRecorder) {
				for _, ev := range []Event{heard("apri note"), call, heard("pad"), heardFinal("apri notepad"), end} {
					r.record(ev)
				}
			},
			want: []string{"user_text: apri note", "user_text: pad"},
		},
		{
			name: "an approval answer is final before its request",
			steps: func(r *transcriptRecorder) {
				for _, ev := range []Event{
					heard("scrivi ciao"), call, heard(" conferma"), heardFinal("conferma"), heardFinal("scrivi ciao"), end,
				} {
					r.record(ev)
				}
			},
			want: []string{"user_text: scrivi ciao", "user_text: conferma"},
		},
		{
			name: "the same words in the next turn are written again",
			steps: func(r *transcriptRecorder) {
				for _, ev := range []Event{heard("avanti"), call, heardFinal("avanti"), end, heard("avanti"), call, end} {
					r.record(ev)
				}
			},
			want: []string{"user_text: avanti", "user_text: avanti"},
		},
		{
			name: "a typed turn echoed by the provider",
			steps: func(r *transcriptRecorder) {
				r.typed("ciao")
				r.record(heardFinal("ciao"))
			},
			want: []string{"user_text: ciao"},
		},
		{
			name: "an interrupted reply",
			steps: func(r *transcriptRecorder) {
				r.record(spoken("Ecco il rias"))
				r.record(Event{Type: EventTurnEnd, Reason: "interrupted"})
			},
			want: []string{"assistant_text: Ecco il rias"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recordTranscript(tc.steps); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
