package live

import (
	"path/filepath"

	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type sessionRuntime struct {
	scheduler  *FrameScheduler
	toolBridge *ToolBridge
	journal    store.Journal
}

func (m *Manager) startRuntime(sess *session, providerSession Session) *sessionRuntime {
	runtime := &sessionRuntime{}
	deps := m.deps.withDefaults()
	state := tools.NewRunState()
	env := tools.ToolEnv{
		Desktop:     deps.Bridge,
		State:       state,
		SettleDelay: deps.SettleDelay,
	}
	if deps.DataDir != "" {
		if journal, err := store.NewFileJournal(filepath.Join(deps.DataDir, "live", sess.id, "events.jsonl")); err == nil {
			runtime.journal = journal
		}
		if deps.Tools != nil {
			if frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{
				Dir: filepath.Join(deps.DataDir, "live", sess.id, "frames"),
			}); err == nil {
				env.Frames = frames
			}
		}
	}
	emit := func(ev Event) {
		m.enqueueEvent(sess, ev)
	}
	caps := sess.adapter.Info().Capabilities
	if deps.Bridge != nil {
		runtime.scheduler = NewFrameScheduler(
			sess.id,
			sess.cfg.Video,
			caps,
			deps.Bridge,
			state,
			providerSession.SendFrame,
			emit,
		)
	}
	if deps.Tools != nil {
		runtime.toolBridge = NewToolBridge(
			sess.ctx,
			sess.id,
			deps,
			providerSession,
			state,
			runtime.scheduler,
			env,
			emit,
			runtime.journal,
		)
	}
	runtime.scheduler.Start(sess.ctx)
	return runtime
}

func (r *sessionRuntime) Close() {
	if r == nil {
		return
	}
	if r.scheduler != nil {
		r.scheduler.Stop()
	}
	if r.toolBridge != nil {
		r.toolBridge.Close()
	}
	if r.journal != nil {
		_ = r.journal.Close()
	}
}

func (m *Manager) enqueueEvent(sess *session, ev Event) {
	if ev.SessionID == "" {
		ev.SessionID = sess.id
	}
	select {
	case sess.eventsCh <- ev:
	case <-sess.ctx.Done():
	}
}
