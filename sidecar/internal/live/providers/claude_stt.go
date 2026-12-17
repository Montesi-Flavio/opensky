package providers

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// Voice input for providers without realtime audio: microphone frames are cut
// into utterances by a simple energy detector and each utterance is
// transcribed by a local whisper.cpp command-line binary.

const (
	sttSampleRate     = 16000
	sttBytesPerMs     = sttSampleRate * 2 / 1000
	sttMinRMS         = 400.0
	sttNoiseFactor    = 3.0
	sttStartFrames    = 3
	sttPreRollMs      = 300
	sttEndSilenceMs   = 800
	sttMinSpeechMs    = 300
	sttMaxUtterMs     = 30000
	sttQueueSize      = 4
	sttCommandTimeout = 90 * time.Second

	envWhisperBin   = "ICODE_DIVE_WHISPER_BIN"
	envWhisperModel = "ICODE_DIVE_WHISPER_MODEL"
	envWhisperLang  = "ICODE_DIVE_WHISPER_LANG"
)

// speechToText transcribes one utterance of 16 kHz mono PCM16.
type speechToText interface {
	Transcribe(ctx context.Context, pcm []byte) (string, error)
}

// whisperFromEnv returns a whisper.cpp transcriber when both the binary and
// the model are configured and exist, else nil.
func whisperFromEnv() speechToText {
	bin := strings.TrimSpace(os.Getenv(envWhisperBin))
	model := strings.TrimSpace(os.Getenv(envWhisperModel))
	if bin == "" || model == "" {
		return nil
	}
	if _, err := os.Stat(bin); err != nil {
		return nil
	}
	if _, err := os.Stat(model); err != nil {
		return nil
	}
	lang := strings.TrimSpace(os.Getenv(envWhisperLang))
	if lang == "" {
		lang = "auto"
	}
	return &whisperCLI{bin: bin, model: model, lang: lang}
}

type whisperCLI struct {
	bin, model, lang string
}

// Bracketed tokens whisper prints for non-speech, e.g. [BLANK_AUDIO], (music).
var whisperNoise = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)`)

func (w *whisperCLI) Transcribe(ctx context.Context, pcm []byte) (string, error) {
	dir, err := os.MkdirTemp("", "icode-dive-stt-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "utterance.wav")
	if err := os.WriteFile(wav, wavBytes(pcm, sttSampleRate), 0o600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, sttCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, w.bin, "-m", w.model, "-f", wav, "-l", w.lang, "-nt", "-np")
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 300 {
			detail = detail[len(detail)-300:]
		}
		return "", fmt.Errorf("whisper failed: %v %s", err, detail)
	}
	text := whisperNoise.ReplaceAllString(stdout.String(), " ")
	return strings.Join(strings.Fields(text), " "), nil
}

func wavBytes(pcm []byte, rate int) []byte {
	var buf bytes.Buffer
	buf.Grow(44 + len(pcm))
	write := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	buf.WriteString("RIFF")
	write(uint32(36 + len(pcm)))
	buf.WriteString("WAVEfmt ")
	write(uint32(16))
	write(uint16(1)) // PCM
	write(uint16(1)) // mono
	write(uint32(rate))
	write(uint32(rate * 2))
	write(uint16(2))
	write(uint16(16))
	buf.WriteString("data")
	write(uint32(len(pcm)))
	buf.Write(pcm)
	return buf.Bytes()
}

// speechInput segments microphone audio and transcribes utterances in order
// on its own goroutine.
type speechInput struct {
	stt          speechToText
	onTranscript func(string)
	emit         func(live.Event)
	ctx          context.Context
	cancel       context.CancelFunc
	queue        chan []byte
	wg           sync.WaitGroup

	mu  sync.Mutex
	seg segmenter
}

func newSpeechInput(ctx context.Context, stt speechToText, onTranscript func(string), emit func(live.Event)) *speechInput {
	ctx, cancel := context.WithCancel(ctx)
	in := &speechInput{
		stt:          stt,
		onTranscript: onTranscript,
		emit:         emit,
		ctx:          ctx,
		cancel:       cancel,
		queue:        make(chan []byte, sttQueueSize),
	}
	in.wg.Add(1)
	go in.run()
	return in
}

func (in *speechInput) Feed(pcm []byte) {
	in.mu.Lock()
	utterance := in.seg.feed(pcm)
	in.mu.Unlock()
	if utterance == nil {
		return
	}
	select {
	case in.queue <- utterance:
	default:
		in.emit(live.Event{Type: live.EventError, Code: live.ErrorMedia, Message: "speech transcription is falling behind; an utterance was dropped", Retryable: true})
	}
}

func (in *speechInput) run() {
	defer in.wg.Done()
	for {
		select {
		case <-in.ctx.Done():
			return
		case pcm := <-in.queue:
			text, err := in.stt.Transcribe(in.ctx, pcm)
			if in.ctx.Err() != nil {
				return
			}
			if err != nil {
				in.emit(live.Event{Type: live.EventError, Code: live.ErrorMedia, Message: sanitizeGeminiMessage(err.Error()), Retryable: true})
				continue
			}
			if text != "" {
				in.onTranscript(text)
			}
		}
	}
}

func (in *speechInput) Close() {
	in.cancel()
	in.wg.Wait()
}

// segmenter is an energy-based voice activity detector over PCM16 frames.
type segmenter struct {
	noise    float64
	voiced   int
	speaking bool
	silence  int // ms
	speech   int // ms of voiced audio in the current utterance
	preRoll  []byte
	buf      []byte
}

// feed returns a finished utterance, or nil.
func (g *segmenter) feed(pcm []byte) []byte {
	ms := len(pcm) / sttBytesPerMs
	level := rms(pcm)
	threshold := math.Max(sttMinRMS, g.noise*sttNoiseFactor)
	loud := level > threshold

	if !g.speaking {
		if loud {
			g.voiced++
		} else {
			g.voiced = 0
			// Track the background level only outside speech.
			if g.noise == 0 {
				g.noise = level
			} else {
				g.noise = 0.95*g.noise + 0.05*level
			}
		}
		g.preRoll = append(g.preRoll, pcm...)
		if max := sttPreRollMs * sttBytesPerMs; len(g.preRoll) > max {
			g.preRoll = g.preRoll[len(g.preRoll)-max:]
		}
		if g.voiced >= sttStartFrames {
			g.speaking = true
			g.buf = append([]byte(nil), g.preRoll...)
			g.preRoll = nil
			g.silence = 0
			g.speech = ms * g.voiced
		}
		return nil
	}

	g.buf = append(g.buf, pcm...)
	if level < threshold*0.7 {
		g.silence += ms
	} else {
		g.silence = 0
		g.speech += ms
	}
	if g.silence < sttEndSilenceMs && len(g.buf) < sttMaxUtterMs*sttBytesPerMs {
		return nil
	}
	out, speech := g.buf, g.speech
	g.speaking, g.voiced, g.silence, g.speech, g.buf = false, 0, 0, 0, nil
	if speech < sttMinSpeechMs {
		return nil
	}
	return out
}

func rms(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}
