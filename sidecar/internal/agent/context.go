package agent

import (
	"fmt"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func cloneMessages(messages []model.Message) []model.Message {
	if len(messages) == 0 {
		return nil
	}
	out := make([]model.Message, len(messages))
	for i, msg := range messages {
		out[i] = model.Message{
			Role:  msg.Role,
			Parts: make([]model.ContentPart, len(msg.Parts)),
		}
		copy(out[i].Parts, msg.Parts)
	}
	return out
}

func observationMessage(frame *desktop.Frame) model.Message {
	mimeType := frame.MimeType
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	text := fmt.Sprintf("Current observation: frame %s", frame.ID)
	if frame.WindowID != "" {
		text += fmt.Sprintf(" (window %s)", frame.WindowID)
	}
	return model.Message{
		Role: model.RoleUser,
		Parts: []model.ContentPart{
			{Type: "text", Text: text},
			model.ImagePart(frame.ID, frame.Path, mimeType),
		},
	}
}

// demoteOldImages replaces image parts with text placeholders so only the most
// recent frame is sent to the model.
func demoteOldImages(messages []model.Message) {
	for i := range messages {
		for j := range messages[i].Parts {
			part := &messages[i].Parts[j]
			if part.Type != "image" {
				continue
			}
			placeholder := "[image omitted]"
			if part.FrameID != "" {
				placeholder = fmt.Sprintf("[frame %s image omitted]", part.FrameID)
			}
			*part = model.ContentPart{Type: "text", Text: placeholder}
		}
	}
}
