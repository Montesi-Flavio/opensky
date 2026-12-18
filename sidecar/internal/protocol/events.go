package protocol

import "github.com/icodehq/icode-dive/sidecar/internal/live"

// LiveEvent is the provider-neutral event delivered on the live.event
// notification. It aliases the runtime event type so the harness and the wire
// contract cannot drift apart.
type LiveEvent = live.Event
