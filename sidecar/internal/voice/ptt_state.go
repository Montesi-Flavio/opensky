package voice

import "time"

const defaultDoubleEscWindow = 500 * time.Millisecond

// KeyKind abstracts physical keys for the pure push-to-talk state machine.
type KeyKind string

const (
	KeyOther KeyKind = "other"
	KeyCtrl  KeyKind = "ctrl"
	KeyShift KeyKind = "shift"
	KeySpace KeyKind = "space"
	KeyEsc   KeyKind = "esc"
)

// KeyEvent is a single translated keyboard transition.
type KeyEvent struct {
	Key      KeyKind
	Down     bool
	Repeat   bool
	Injected bool
	At       time.Time
}

// PTTState implements hold-to-talk plus double-Esc stop. It is not safe for
// concurrent use; the Windows hook invokes it from a single message-loop thread.
type PTTState struct {
	doubleEscWindow time.Duration

	ctrl   bool
	shift  bool
	space  bool
	active bool

	lastEsc    time.Time
	hasLastEsc bool
}

func NewPTTState(doubleEscWindow time.Duration) *PTTState {
	if doubleEscWindow <= 0 {
		doubleEscWindow = defaultDoubleEscWindow
	}
	return &PTTState{doubleEscWindow: doubleEscWindow}
}

// Handle consumes one key event and returns zero or more actions to emit.
func (s *PTTState) Handle(ev KeyEvent) []PTTEvent {
	if ev.Injected {
		return nil
	}
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	at := ev.At.UnixMilli()

	if ev.Key != KeyEsc && ev.Down && !ev.Repeat {
		s.hasLastEsc = false
	}

	switch ev.Key {
	case KeyEsc:
		if !ev.Down || ev.Repeat {
			return nil
		}
		if s.hasLastEsc && !ev.At.Before(s.lastEsc) && ev.At.Sub(s.lastEsc) <= s.doubleEscWindow {
			s.hasLastEsc = false
			return []PTTEvent{{Action: ActionStop, At: at}}
		}
		s.hasLastEsc = true
		s.lastEsc = ev.At
		return nil

	case KeyCtrl:
		if ev.Down {
			s.ctrl = true
			return nil
		}
		s.ctrl = false
		if s.active {
			s.active = false
			return []PTTEvent{{Action: ActionReleased, At: at}}
		}
		return nil

	case KeyShift:
		if ev.Down {
			s.shift = true
			return nil
		}
		s.shift = false
		if s.active {
			s.active = false
			return []PTTEvent{{Action: ActionReleased, At: at}}
		}
		return nil

	case KeySpace:
		if ev.Down {
			firstDown := !s.space
			s.space = true
			if firstDown && !ev.Repeat && s.ctrl && s.shift && !s.active {
				s.active = true
				return []PTTEvent{{Action: ActionPressed, At: at}}
			}
			return nil
		}
		s.space = false
		if s.active {
			s.active = false
			return []PTTEvent{{Action: ActionReleased, At: at}}
		}
		return nil

	default:
		return nil
	}
}
