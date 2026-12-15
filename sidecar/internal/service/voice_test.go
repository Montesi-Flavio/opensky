package service

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/voice"
)

type funcTranscriber func(context.Context, voice.AudioClip) (string, error)

func (f funcTranscriber) Transcribe(ctx context.Context, clip voice.AudioClip) (string, error) {
	return f(ctx, clip)
}

func tonePCMForService(durationMs int, amplitude float64) []byte {
	samples := voice.SampleRate * durationMs / 1000
	out := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		value := amplitude * math.Sin(2*math.Pi*440*float64(i)/voice.SampleRate)
		sample := int16(math.Round(value * 32767))
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(sample))
	}
	return out
}

func newVoiceTestManager(t *testing.T, cfg config.Config) (*voiceManager, chan voice.Event) {
	t.Helper()
	baseCtx, cancel := context.WithCancel(context.Background())
	m := newVoiceManager(cfg, baseCtx)
	events := make(chan voice.Event, 32)
	m.SetSink(func(ev voice.Event) error {
		events <- ev
		return nil
	})
	t.Cleanup(func() {
		cancel()
		m.Wait()
	})
	return m, events
}

func nextVoiceEvent(t *testing.T, events <-chan voice.Event, timeout time.Duration) voice.Event {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(timeout):
		t.Fatal("timed out waiting for voice event")
		return voice.Event{}
	}
}

func TestVoiceLifecycleTranscript(t *testing.T) {
	cfg := config.Default()
	m, events := newVoiceTestManager(t, cfg)

	var gotClip voice.AudioClip
	m.SetTranscriber(funcTranscriber(func(ctx context.Context, clip voice.AudioClip) (string, error) {
		gotClip = clip
		return "  hello voice  ", nil
	}))

	start, err := m.Start(voice.SampleRate, voice.Channels, voice.Format)
	if err != nil {
		t.Fatalf("Start(): %v", err)
	}
	if start.SessionID != "voice_1" || start.State != voice.StateListening {
		t.Fatalf("start result = %+v", start)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.Type != voice.EventState || ev.State != voice.StateListening || ev.SessionID != "voice_1" {
		t.Fatalf("listening event = %+v", ev)
	}

	if _, err := m.Start(voice.SampleRate, voice.Channels, voice.Format); err == nil {
		t.Fatal("expected busy error")
	} else {
		assertServiceErrorCode(t, err, CodeVoiceBusy)
	}

	if err := m.AppendPCM(start.SessionID, tonePCMForService(500, 0.3)); err != nil {
		t.Fatalf("AppendPCM(): %v", err)
	}
	stop, err := m.Stop(start.SessionID)
	if err != nil {
		t.Fatalf("Stop(): %v", err)
	}
	if !stop.OK || stop.SessionID != "voice_1" {
		t.Fatalf("stop result = %+v", stop)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.Type != voice.EventState || ev.State != voice.StateProcessing {
		t.Fatalf("processing event = %+v", ev)
	}
	transcript := nextVoiceEvent(t, events, time.Second)
	if transcript.Type != voice.EventTranscript || transcript.Text != "hello voice" || !transcript.Final ||
		transcript.SessionID != "voice_1" || transcript.ProcessingMs < 0 || transcript.DurationMs != 500 {
		t.Fatalf("transcript event = %+v", transcript)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.Type != voice.EventState || ev.State != voice.StateIdle {
		t.Fatalf("idle event = %+v", ev)
	}
	if gotClip.SampleRate != voice.SampleRate || len(gotClip.PCM) != 500*voice.SampleRate/1000*2 {
		t.Fatalf("clip sampleRate=%d len=%d", gotClip.SampleRate, len(gotClip.PCM))
	}
	m.Wait()

	// Session IDs increment and the manager returns to idle.
	start2, err := m.Start(voice.SampleRate, voice.Channels, voice.Format)
	if err != nil || start2.SessionID != "voice_2" {
		t.Fatalf("second Start() = %+v err=%v", start2, err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateListening {
		t.Fatalf("second listening event = %+v", ev)
	}
	if _, err := m.Cancel(start2.SessionID); err != nil {
		t.Fatalf("Cancel(): %v", err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle || ev.SessionID != "voice_2" {
		t.Fatalf("cancel idle event = %+v", ev)
	}
}

func TestVoiceValidationAndBusyCancel(t *testing.T) {
	cfg := config.Default()
	m, events := newVoiceTestManager(t, cfg)

	if _, err := m.Start(48000, 1, "pcm16"); err == nil {
		t.Fatal("expected unsupported format error")
	} else {
		assertServiceErrorCode(t, err, CodeInvalidParams)
	}
	if _, err := m.Start(voice.SampleRate, voice.Channels, voice.Format); err != nil {
		t.Fatalf("Start(): %v", err)
	}
	nextVoiceEvent(t, events, time.Second) // listening

	if err := m.AppendPCM("voice_1", []byte{1, 2, 3}); err == nil {
		t.Fatal("expected odd pcm error")
	} else {
		assertServiceErrorCode(t, err, CodeInvalidParams)
	}
	if err := m.AppendPCM("voice_999", tonePCMForService(20, 0.2)); err == nil {
		t.Fatal("expected wrong session error")
	} else {
		assertServiceErrorCode(t, err, CodeVoiceNotFound)
	}
	if _, err := m.Cancel("voice_999"); err == nil {
		t.Fatal("expected cancel wrong session error")
	} else {
		assertServiceErrorCode(t, err, CodeVoiceNotFound)
	}
	// Wrong-session cancel must not disturb the active session.
	if err := m.AppendPCM("voice_1", tonePCMForService(20, 0.2)); err != nil {
		t.Fatalf("AppendPCM after wrong cancel: %v", err)
	}
	if _, err := m.Cancel("voice_1"); err != nil {
		t.Fatalf("Cancel(): %v", err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
		t.Fatalf("idle event = %+v", ev)
	}
	// Canceling while idle is an idempotent no-op.
	if res, err := m.Cancel(""); err != nil || !res.OK {
		t.Fatalf("idle cancel = %+v err=%v", res, err)
	}
	if _, err := m.Stop("voice_1"); err == nil {
		t.Fatal("expected stop unknown session error")
	} else {
		assertServiceErrorCode(t, err, CodeVoiceNotFound)
	}
}

func TestVoiceNoSpeech(t *testing.T) {
	cfg := config.Default()
	m, events := newVoiceTestManager(t, cfg)
	called := false
	m.SetTranscriber(funcTranscriber(func(context.Context, voice.AudioClip) (string, error) {
		called = true
		return "should not happen", nil
	}))
	start, err := m.Start(voice.SampleRate, voice.Channels, voice.Format)
	if err != nil {
		t.Fatalf("Start(): %v", err)
	}
	nextVoiceEvent(t, events, time.Second) // listening
	if err := m.AppendPCM(start.SessionID, make([]byte, voice.SampleRate*2)); err != nil {
		t.Fatalf("AppendPCM(): %v", err)
	}
	if _, err := m.Stop(start.SessionID); err != nil {
		t.Fatalf("Stop(): %v", err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateProcessing {
		t.Fatalf("processing event = %+v", ev)
	}
	errEv := nextVoiceEvent(t, events, time.Second)
	if errEv.Type != voice.EventError || errEv.Code != voice.CodeNoSpeech {
		t.Fatalf("error event = %+v", errEv)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
		t.Fatalf("idle event = %+v", ev)
	}
	if called {
		t.Fatal("transcriber should not be called for silence")
	}
	m.Wait()
}

func TestVoiceCancelSuppressesTranscript(t *testing.T) {
	cfg := config.Default()
	m, events := newVoiceTestManager(t, cfg)
	started := make(chan struct{})
	m.SetTranscriber(funcTranscriber(func(ctx context.Context, _ voice.AudioClip) (string, error) {
		close(started)
		<-ctx.Done()
		return "late transcript", ctx.Err()
	}))
	start, err := m.Start(voice.SampleRate, voice.Channels, voice.Format)
	if err != nil {
		t.Fatalf("Start(): %v", err)
	}
	nextVoiceEvent(t, events, time.Second) // listening
	if err := m.AppendPCM(start.SessionID, tonePCMForService(400, 0.3)); err != nil {
		t.Fatalf("AppendPCM(): %v", err)
	}
	if _, err := m.Stop(start.SessionID); err != nil {
		t.Fatalf("Stop(): %v", err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateProcessing {
		t.Fatalf("processing event = %+v", ev)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("transcriber did not start")
	}
	if res, err := m.Cancel(start.SessionID); err != nil || !res.OK {
		t.Fatalf("Cancel(): %+v err=%v", res, err)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
		t.Fatalf("idle event = %+v", ev)
	}
	m.Wait()
	select {
	case ev := <-events:
		t.Fatalf("unexpected event after cancel: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestVoiceMaxDuration(t *testing.T) {
	cfg := config.Default()
	cfg.VoiceMaxDuration = 100 * time.Millisecond
	m, events := newVoiceTestManager(t, cfg)
	start, err := m.Start(voice.SampleRate, voice.Channels, voice.Format)
	if err != nil {
		t.Fatalf("Start(): %v", err)
	}
	nextVoiceEvent(t, events, time.Second) // listening
	if err := m.AppendPCM(start.SessionID, make([]byte, voice.BytesPerFrame*3)); err != nil {
		t.Fatalf("AppendPCM within limit: %v", err)
	}
	err = m.AppendPCM(start.SessionID, make([]byte, voice.BytesPerFrame*3))
	if err == nil {
		t.Fatal("expected max duration error")
	}
	errEv := nextVoiceEvent(t, events, time.Second)
	if errEv.Type != voice.EventError || errEv.Code != voice.CodeVoiceTooLong {
		t.Fatalf("overflow event = %+v", errEv)
	}
	if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
		t.Fatalf("idle after overflow = %+v", ev)
	}
	if _, err := m.Stop(start.SessionID); err == nil {
		t.Fatal("expected session to be cleared after overflow")
	}
}

func TestVoiceTranscriptErrorsAndTimeout(t *testing.T) {
	t.Run("empty transcript", func(t *testing.T) {
		cfg := config.Default()
		m, events := newVoiceTestManager(t, cfg)
		m.SetTranscriber(funcTranscriber(func(context.Context, voice.AudioClip) (string, error) {
			return "   ", nil
		}))
		start, _ := m.Start(voice.SampleRate, voice.Channels, voice.Format)
		nextVoiceEvent(t, events, time.Second)
		_ = m.AppendPCM(start.SessionID, tonePCMForService(300, 0.3))
		_, _ = m.Stop(start.SessionID)
		nextVoiceEvent(t, events, time.Second) // processing
		errEv := nextVoiceEvent(t, events, time.Second)
		if errEv.Type != voice.EventError || errEv.Code != voice.CodeEmptyTranscript {
			t.Fatalf("error event = %+v", errEv)
		}
		if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
			t.Fatalf("idle = %+v", ev)
		}
		m.Wait()
	})

	t.Run("stt failure", func(t *testing.T) {
		cfg := config.Default()
		m, events := newVoiceTestManager(t, cfg)
		m.SetTranscriber(funcTranscriber(func(context.Context, voice.AudioClip) (string, error) {
			return "", errors.New("stt server exploded")
		}))
		start, _ := m.Start(voice.SampleRate, voice.Channels, voice.Format)
		nextVoiceEvent(t, events, time.Second)
		_ = m.AppendPCM(start.SessionID, tonePCMForService(300, 0.3))
		_, _ = m.Stop(start.SessionID)
		nextVoiceEvent(t, events, time.Second)
		errEv := nextVoiceEvent(t, events, time.Second)
		if errEv.Type != voice.EventError || errEv.Code != voice.CodeSTTFailed || !strings.Contains(errEv.Message, "stt server exploded") {
			t.Fatalf("error event = %+v", errEv)
		}
		if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
			t.Fatalf("idle = %+v", ev)
		}
		m.Wait()
	})

	t.Run("stt timeout", func(t *testing.T) {
		cfg := config.Default()
		cfg.STTTimeout = 20 * time.Millisecond
		m, events := newVoiceTestManager(t, cfg)
		m.SetTranscriber(funcTranscriber(func(ctx context.Context, _ voice.AudioClip) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		}))
		start, _ := m.Start(voice.SampleRate, voice.Channels, voice.Format)
		nextVoiceEvent(t, events, time.Second)
		_ = m.AppendPCM(start.SessionID, tonePCMForService(300, 0.3))
		_, _ = m.Stop(start.SessionID)
		nextVoiceEvent(t, events, time.Second)
		errEv := nextVoiceEvent(t, events, time.Second)
		if errEv.Type != voice.EventError || errEv.Code != voice.CodeSTTFailed || errEv.Message != "transcription timed out" {
			t.Fatalf("error event = %+v", errEv)
		}
		if ev := nextVoiceEvent(t, events, time.Second); ev.State != voice.StateIdle {
			t.Fatalf("idle = %+v", ev)
		}
		m.Wait()
	})
}
