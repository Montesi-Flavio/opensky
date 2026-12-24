package execution

import (
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func TestFailedActions(t *testing.T) {
	ok, failed := tools.ToolResult{OK: true}, tools.ToolResult{Error: "stale"}
	for name, tc := range map[string]struct {
		steps   []string // "-" marks a failure
		turn    uint64
		blocked bool
	}{
		"nothing failed":        {[]string{"type"}, 1, false},
		"failed":                {[]string{"type-"}, 1, true},
		"retried":               {[]string{"type-", "type"}, 1, false},
		"other way":             {[]string{"click-", "press"}, 1, false},
		"only switched windows": {[]string{"type-", "focus_window"}, 1, true},
		"reads do not count":    {[]string{"type-", "observe"}, 1, true},
		"failed batch":          {[]string{"act-"}, 1, true},
		"earlier request":       {[]string{"type-"}, 2, false},
	} {
		var f failedActions
		for _, step := range tc.steps {
			tool, bad := strings.CutSuffix(step, "-")
			result := ok
			if bad {
				result = failed
			}
			f.record(model.ToolCall{Name: tool}, result, 1)
		}
		if got := f.blockDone("done", tc.turn); (got != "") != tc.blocked {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestSameButForMotion(t *testing.T) {
	thumb := func(cells ...[3]int) desktop.Thumbnail {
		gray := make([]byte, 64*36)
		for _, c := range cells {
			gray[c[1]*64+c[0]] = byte(c[2])
		}
		return desktop.Thumbnail{Width: 64, Height: 36, Gray: gray}
	}
	area := func(x, y, w, h, shade int) (cells [][3]int) {
		for i := 0; i < w*h; i++ {
			cells = append(cells, [3]int{x + i%w, y + i/w, shade})
		}
		return
	}
	video := func(shade int) [][3]int { return area(5, 5, 20, 12, shade) }
	popup := area(40, 10, 10, 10, 200)
	for name, tc := range map[string]struct {
		before, now, next desktop.Thumbnail
		want              bool
	}{
		"video":              {thumb(video(50)...), thumb(video(90)...), thumb(video(120)...), true},
		"video and popup":    {thumb(video(50)...), thumb(append(video(90), popup...)...), thumb(append(video(120), popup...)...), false},
		"popup, no movement": {thumb(), thumb(popup...), thumb(popup...), false},
		"everything moves":   {thumb(), thumb(area(0, 0, 64, 30, 90)...), thumb(area(0, 0, 64, 30, 50)...), false},
	} {
		if got := sameButForMotion(tc.before, []desktop.Thumbnail{tc.now, tc.next}); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
