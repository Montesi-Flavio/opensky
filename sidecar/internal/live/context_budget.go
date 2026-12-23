package live

import (
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	defaultContextMaxTokens = 128_000
	contextSoftRatio        = 0.55
	contextHardRatio        = 0.75
	contextImageTokensMin   = 256
	contextImageTokensMax   = 2048
	contextPCMBytesPerToken = 1200
)

type ContextLevel int

const (
	ContextOK ContextLevel = iota
	ContextSoft
	ContextHard
)

// ContextBudget tracks a conservative estimate of provider input tokens for
// the active live session. Realtime providers do not expose a deletable
// conversation, so the harness uses this estimate to shrink payloads and
// proactively replace the connection before the provider's hard limit is hit.
type ContextBudget struct {
	mu sync.Mutex

	maxTokens  int
	softTokens int
	hardTokens int
	used       int
	softLogged bool
}

func NewContextBudget(maxTokens int) *ContextBudget {
	if maxTokens <= 0 {
		maxTokens = defaultContextMaxTokens
	}
	return &ContextBudget{
		maxTokens:  maxTokens,
		softTokens: int(float64(maxTokens) * contextSoftRatio),
		hardTokens: int(float64(maxTokens) * contextHardRatio),
	}
}

func estimateTextTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	runes := utf8.RuneCountInString(text)
	if runes == 0 {
		return 0
	}
	// CJK text is ~1 token per character; ASCII/JSON is ~4 bytes per token.
	if len(text)/runes >= 2 {
		return runes
	}
	return len(text)/4 + 1
}

func estimateImageTokens(width, height int) int {
	if width <= 0 || height <= 0 {
		return 800
	}
	tokens := width * height / 750
	if tokens < contextImageTokensMin {
		tokens = contextImageTokensMin
	}
	if tokens > contextImageTokensMax {
		tokens = contextImageTokensMax
	}
	return tokens
}

func estimateAudioTokens(pcmBytes int) int {
	if pcmBytes <= 0 {
		return 0
	}
	tokens := pcmBytes / contextPCMBytesPerToken
	if tokens <= 0 {
		tokens = 1
	}
	return tokens
}

func (b *ContextBudget) add(tokens int) {
	if b == nil || tokens <= 0 {
		return
	}
	b.mu.Lock()
	b.used += tokens
	if !b.softLogged && b.used >= b.softTokens {
		b.softLogged = true
	}
	b.mu.Unlock()
}

func (b *ContextBudget) AddText(text string) { b.add(estimateTextTokens(text)) }

func (b *ContextBudget) AddTextTokens(tokens int) { b.add(tokens) }

func (b *ContextBudget) AddImage(width, height int) {
	b.add(estimateImageTokens(width, height))
}

func (b *ContextBudget) AddAudioIn(pcmBytes int) { b.add(estimateAudioTokens(pcmBytes)) }

func (b *ContextBudget) AddAudioOut(pcmBytes int) { b.add(estimateAudioTokens(pcmBytes)) }

func (b *ContextBudget) AddToolResultBytes(bytes int) {
	if bytes <= 0 {
		return
	}
	b.add((bytes + 3) / 4)
}

func (b *ContextBudget) Reset(systemText string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.used = estimateTextTokens(systemText)
	b.softLogged = false
	b.mu.Unlock()
}

func (b *ContextBudget) Level() ContextLevel {
	if b == nil {
		return ContextOK
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used >= b.hardTokens {
		return ContextHard
	}
	if b.used >= b.softTokens {
		return ContextSoft
	}
	return ContextOK
}

func (b *ContextBudget) Soft() bool {
	return b.Level() >= ContextSoft
}

func (b *ContextBudget) Hard() bool {
	return b.Level() == ContextHard
}

func (b *ContextBudget) Used() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

func (b *ContextBudget) Max() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.maxTokens
}
