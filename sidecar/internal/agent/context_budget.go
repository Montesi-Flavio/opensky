package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	DefaultContextTokens      = 32000
	DefaultKeepRecentUnits    = 3
	ImageTokenCost            = 1500
	defaultCompactionMaxLines = 40

	// compactedHistoryPrefix starts the user message that holds a summary of
	// compacted tool rounds.
	compactedHistoryPrefix = "[Compacted history:"
)

type ContextConfig struct {
	MaxTokens       int
	KeepRecentUnits int
}

func DefaultContextConfig() ContextConfig {
	return ContextConfig{
		MaxTokens:       DefaultContextTokens,
		KeepRecentUnits: DefaultKeepRecentUnits,
	}
}

func normalizeContextConfig(cfg ContextConfig) ContextConfig {
	defaults := DefaultContextConfig()
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = defaults.MaxTokens
	}
	if cfg.KeepRecentUnits <= 0 {
		cfg.KeepRecentUnits = defaults.KeepRecentUnits
	}
	return cfg
}

func EstimateTokens(messages []model.Message) int {
	total := 0
	for _, msg := range messages {
		total += 4 // role/overhead
		for _, part := range msg.Parts {
			total += 4
			switch part.Type {
			case "text":
				total += estimateTextTokens(part.Text)
			case "image":
				total += ImageTokenCost
			case "tool_call":
				total += 10 + estimateTextTokens(part.Name) + estimateTextTokens(string(part.Input))
			case "tool_result":
				total += 10 + estimateTextTokens(part.Name) + estimateTextTokens(part.Output)
			}
		}
	}
	return total
}

func estimateTextTokens(text string) int {
	if text == "" {
		return 0
	}
	ascii, nonASCII := 0, 0
	for _, r := range text {
		if r < 128 {
			ascii++
		} else {
			nonASCII++
		}
	}
	tokens := (ascii+3)/4 + nonASCII
	if tokens == 0 {
		tokens = 1
	}
	return tokens
}

type messageUnit struct {
	messages []model.Message
}

func splitMessageUnits(messages []model.Message) []messageUnit {
	var units []messageUnit
	var current []model.Message
	for _, msg := range messages {
		if msg.Role == model.RoleAssistant && len(current) > 0 {
			units = append(units, messageUnit{messages: current})
			current = nil
		}
		current = append(current, msg)
	}
	if len(current) > 0 {
		units = append(units, messageUnit{messages: current})
	}
	return units
}

// projectContext compacts old tool rounds into a summary when the estimated
// token count exceeds the configured budget. The returned messages always keep
// the original task, the latest recent unit (including its image), and failure
// evidence from compacted units.
func projectContext(messages []model.Message, cfg ContextConfig) (out []model.Message, compacted bool, dropped int, estimated int) {
	cfg = normalizeContextConfig(cfg)
	if len(messages) == 0 {
		return messages, false, 0, 0
	}
	initialEstimate := EstimateTokens(messages)
	if initialEstimate <= cfg.MaxTokens {
		return messages, false, 0, initialEstimate
	}

	prefixLen := preservedPrefixLen(messages)
	prefix := messages[:prefixLen]
	units := splitMessageUnits(messages[prefixLen:])
	if len(units) == 0 {
		return messages, false, 0, initialEstimate
	}

	maxKeep := cfg.KeepRecentUnits
	if maxKeep > len(units) {
		maxKeep = len(units)
	}
	if maxKeep < 1 {
		maxKeep = 1
	}

	var chosen []model.Message
	chosenDropped := 0
	chosenCompacted := false
	chosenEstimate := initialEstimate

	for keep := maxKeep; keep >= 1; keep-- {
		olderCount := len(units) - keep
		older := units[:olderCount]
		kept := units[olderCount:]

		candidate := make([]model.Message, 0, len(messages))
		candidate = append(candidate, prefix...)
		droppedMessages := 0
		if len(older) > 0 {
			for _, unit := range older {
				droppedMessages += len(unit.messages)
			}
			summary := summarizeUnits(older)
			if summary == "" {
				summary = fmt.Sprintf("[Compacted history: %d earlier messages omitted]", droppedMessages)
			}
			candidate = append(candidate, model.Message{
				Role:  model.RoleUser,
				Parts: []model.ContentPart{{Type: "text", Text: summary}},
			})
		}
		for _, unit := range kept {
			candidate = append(candidate, unit.messages...)
		}

		var trimmed bool
		if EstimateTokens(candidate) > cfg.MaxTokens {
			candidate, trimmed = trimMessagesToBudget(candidate, cfg.MaxTokens)
		}
		estimate := EstimateTokens(candidate)
		if estimate <= cfg.MaxTokens || keep == 1 {
			chosen = candidate
			chosenDropped = droppedMessages
			chosenCompacted = droppedMessages > 0 || trimmed
			chosenEstimate = estimate
			break
		}
	}
	if chosen == nil {
		return messages, false, 0, initialEstimate
	}
	if !chosenCompacted {
		return messages, false, 0, initialEstimate
	}
	return chosen, true, chosenDropped, chosenEstimate
}

func summarizeUnits(units []messageUnit) string {
	var lines []string
	lastFailure := ""
	rounds := 0
	for _, unit := range units {
		unitRounds := 1
		results := make(map[string]model.ContentPart)
		calls := make(map[string]bool)
		for _, msg := range unit.messages {
			for _, part := range msg.Parts {
				switch part.Type {
				case "tool_call":
					calls[part.ToolCallID] = true
				case "tool_result":
					if part.ToolCallID != "" {
						results[part.ToolCallID] = part
					}
				}
			}
		}
		for _, msg := range unit.messages {
			for _, part := range msg.Parts {
				switch part.Type {
				case "tool_call":
					input := compactJSON(part.Input)
					line := fmt.Sprintf("- %s(%s)", part.Name, truncateRunesText(input, 80))
					if result, ok := results[part.ToolCallID]; ok {
						okStatus := true
						if result.OK != nil {
							okStatus = *result.OK
						}
						if okStatus {
							line += ": ok"
						} else {
							detail := oneLine(result.Output)
							if detail == "" {
								detail = "failed"
							}
							line += ": FAILED: " + truncateRunesText(detail, 120)
							lastFailure = line
						}
					}
					lines = append(lines, line)
				case "text":
					if msg.Role == model.RoleUser && strings.HasPrefix(part.Text, compactedHistoryPrefix) {
						// A summary from an earlier compaction: carry its lines
						// forward so failure evidence is not lost on the next pass.
						carried, carriedRounds := parseCompactedSummary(part.Text)
						unitRounds = carriedRounds
						for _, line := range carried {
							lines = append(lines, line)
							if strings.Contains(line, " FAILED: ") {
								lastFailure = line
							}
						}
					} else if msg.Role == model.RoleAssistant && strings.TrimSpace(part.Text) != "" {
						lines = append(lines, "- assistant: "+truncateRunesText(oneLine(part.Text), 120))
					}
				case "tool_result":
					if part.ToolCallID == "" || !calls[part.ToolCallID] {
						line := fmt.Sprintf("- %s: result", part.Name)
						if part.OK != nil && !*part.OK {
							line += " FAILED: " + truncateRunesText(oneLine(part.Output), 120)
							lastFailure = line
						}
						lines = append(lines, line)
					}
				}
			}
		}
		rounds += unitRounds
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > defaultCompactionMaxLines {
		lines = lines[len(lines)-defaultCompactionMaxLines:]
	}
	if lastFailure != "" {
		found := false
		for _, line := range lines {
			if line == lastFailure {
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, lastFailure)
		}
	}
	return fmt.Sprintf("%s %d earlier tool rounds]\n%s", compactedHistoryPrefix, rounds, strings.Join(lines, "\n"))
}

// parseCompactedSummary returns the lines and the number of tool rounds covered
// by a summary written by summarizeUnits. A summary without a readable round
// count (such as the "messages omitted" fallback) counts as one round.
func parseCompactedSummary(text string) (lines []string, rounds int) {
	header, body, _ := strings.Cut(text, "\n")
	rounds = 1
	var n int
	if _, err := fmt.Sscanf(header, compactedHistoryPrefix+" %d earlier tool rounds]", &n); err == nil && n > 0 {
		rounds = n
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, rounds
}

// preservedPrefixLen returns the count of leading messages that compaction and
// trimming must never drop: any system prompt(s) plus the original task message.
func preservedPrefixLen(messages []model.Message) int {
	n := 0
	for n < len(messages) && messages[n].Role == model.RoleSystem {
		n++
	}
	if n < len(messages) {
		n++
	}
	return n
}

func trimMessagesToBudget(messages []model.Message, maxTokens int) ([]model.Message, bool) {
	if EstimateTokens(messages) <= maxTokens {
		return messages, false
	}
	preserved := preservedPrefixLen(messages)
	current := messages
	trimmedAny := false
	for _, limit := range []int{240, 100, 32} {
		candidate := cloneMessages(current)
		trimmed := false
		for i := range candidate {
			if i < preserved {
				continue // always preserve the system prompt and original task
			}
			for j := range candidate[i].Parts {
				part := &candidate[i].Parts[j]
				switch part.Type {
				case "text":
					if strings.HasPrefix(part.Text, compactedHistoryPrefix) {
						continue // keep the compaction summary intact
					}
					if text, changed := truncateRunes(part.Text, limit); changed {
						part.Text = text
						trimmed = true
					}
				case "tool_result":
					if text, changed := truncateRunes(part.Output, limit); changed {
						part.Output = text
						trimmed = true
					}
				}
			}
		}
		if !trimmed {
			break
		}
		trimmedAny = true
		current = candidate
		if EstimateTokens(current) <= maxTokens {
			return current, true
		}
	}
	if trimmedAny {
		return current, true
	}
	return messages, false
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return oneLine(string(raw))
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return oneLine(string(raw))
	}
	return string(normalized)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func truncateRunes(text string, limit int) (string, bool) {
	if limit <= 0 {
		return text, false
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text, false
	}
	return string(runes[:limit]) + "...[truncated]", true
}

func truncateRunesText(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}
