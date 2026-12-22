package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FixtureBridge is a deterministic desktop bridge that renders a fixed fixture
// screen from PNG images and routes clicks/typing/scroll into an event
// endpoint. It exists for repeatable evaluation without touching a real desktop.
type FixtureBridge struct {
	mu         sync.Mutex
	images     map[string]image.Image
	state      string // "", "typed", "saved", "issues", "docs", "launch"
	scrolled   bool
	focused    string
	nameValue  string
	version    int
	generation int
	eventURL   string
	stateURL   string
	client     *http.Client
}

// NewFixtureBridge loads the fixture images configured by env vars.
func NewFixtureBridge() (*FixtureBridge, error) {
	topPath := strings.TrimSpace(os.Getenv("ICODE_DIVE_FIXTURE_TOP_IMAGE"))
	bottomPath := strings.TrimSpace(os.Getenv("ICODE_DIVE_FIXTURE_BOTTOM_IMAGE"))
	if topPath == "" || bottomPath == "" {
		return nil, errors.New("fixture bridge requires ICODE_DIVE_FIXTURE_TOP_IMAGE and ICODE_DIVE_FIXTURE_BOTTOM_IMAGE")
	}
	top, err := loadFixtureImage(topPath)
	if err != nil {
		return nil, fmt.Errorf("load fixture top image: %w", err)
	}
	bottom, err := loadFixtureImage(bottomPath)
	if err != nil {
		return nil, fmt.Errorf("load fixture bottom image: %w", err)
	}
	dir := filepath.Dir(topPath)
	images := map[string]image.Image{
		"top":    top,
		"bottom": bottom,
	}
	for _, name := range []string{
		"issues", "docs", "launch", "saved", "saved-alice", "saved-bob",
		"typed", "typed-alice", "typed-bob",
	} {
		path := filepath.Join(dir, name+".png")
		if img, err := loadFixtureImage(path); err == nil {
			images[name] = img
		}
	}
	return &FixtureBridge{
		images:   images,
		eventURL: strings.TrimSpace(os.Getenv("ICODE_DIVE_FIXTURE_EVENT_URL")),
		stateURL: strings.TrimSpace(os.Getenv("ICODE_DIVE_FIXTURE_STATE_URL")),
		client:   &http.Client{Timeout: 2 * time.Second},
	}, nil
}

func loadFixtureImage(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

func fixtureWindow() WindowInfo {
	return WindowInfo{
		ID:          "fixture-win",
		Title:       "iCode Dive Fixture",
		ProcessID:   1,
		ProcessName: "fixture-bridge",
		Rect:        Rect{X: 0, Y: 0, Width: 1280, Height: 758},
		DPIScale:    1,
	}
}

func (b *FixtureBridge) ActiveWindow(ctx context.Context) (WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return WindowInfo{}, err
	}
	b.syncState()
	return fixtureWindow(), nil
}

func (b *FixtureBridge) FocusWindow(ctx context.Context, _ string) error {
	return ctx.Err()
}

// syncState resets bridge UI state when the evaluator starts a new task.
func (b *FixtureBridge) syncState() {
	if b.stateURL == "" {
		return
	}
	resp, err := b.client.Get(b.stateURL)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var payload struct {
		Generation int `json:"generation"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return
	}
	b.mu.Lock()
	if payload.Generation != b.generation {
		b.generation = payload.Generation
		b.state = ""
		b.scrolled = false
		b.focused = ""
		b.nameValue = ""
		b.version++
	}
	b.mu.Unlock()
}

func (b *FixtureBridge) imageLocked() image.Image {
	switch b.state {
	case "issues":
		if img, ok := b.images["issues"]; ok {
			return img
		}
	case "docs":
		if img, ok := b.images["docs"]; ok {
			return img
		}
	case "launch":
		if img, ok := b.images["launch"]; ok {
			return img
		}
	case "saved":
		key := "saved-" + strings.ToLower(strings.TrimSpace(b.nameValue))
		if img, ok := b.images[key]; ok {
			return img
		}
		if img, ok := b.images["saved"]; ok {
			return img
		}
	case "typed":
		key := "typed-" + strings.ToLower(strings.TrimSpace(b.nameValue))
		if img, ok := b.images[key]; ok {
			return img
		}
		if img, ok := b.images["typed"]; ok {
			return img
		}
	}
	if b.scrolled {
		if img, ok := b.images["bottom"]; ok {
			return img
		}
	}
	return b.images["top"]
}

func (b *FixtureBridge) Capture(ctx context.Context, _ CaptureRequest) (CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return CaptureResult{}, err
	}
	b.syncState()
	b.mu.Lock()
	img := b.imageLocked()
	b.mu.Unlock()
	return CaptureResult{Window: fixtureWindow(), Image: img}, nil
}

type fixtureEvent struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Value string `json:"value,omitempty"`
}

type fixtureTarget struct {
	id   string
	box  [4]int // x1,y1,x2,y2 in window pixels
	kind string // button, input
}

func fixtureTargets(state string, scrolled bool) []fixtureTarget {
	targets := []fixtureTarget{
		{id: "docs", box: [4]int{930, 24, 1110, 68}, kind: "button"},
		{id: "issues", box: [4]int{1124, 24, 1256, 68}, kind: "button"},
	}
	switch state {
	case "issues", "docs", "launch":
		return targets
	}
	if scrolled && state != "saved" && state != "typed" {
		targets = append(targets, fixtureTarget{id: "launch", box: [4]int{560, 320, 720, 368}, kind: "button"})
		return targets
	}
	targets = append(targets,
		fixtureTarget{id: "name", box: [4]int{80, 280, 440, 320}, kind: "input"},
		fixtureTarget{id: "save", box: [4]int{460, 280, 580, 320}, kind: "button"},
	)
	return targets
}

func inBox(x, y int, box [4]int) bool {
	return x >= box[0] && x <= box[2] && y >= box[1] && y <= box[3]
}

func (b *FixtureBridge) Execute(ctx context.Context, action Action) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	window := fixtureWindow()
	if action.WindowID != "" && action.WindowID != window.ID {
		return ActionResult{}, errors.New("desktop: target window is no longer active")
	}
	var events []fixtureEvent
	b.mu.Lock()
	switch action.Type {
	case "click":
		x := NormalizeToWindowPixel(action.NormX, window.Rect.Width)
		y := NormalizeToWindowPixel(action.NormY, window.Rect.Height)
		hit := false
		for _, target := range fixtureTargets(b.state, b.scrolled) {
			if !inBox(x, y, target.box) {
				continue
			}
			hit = true
			if target.kind == "input" {
				b.focused = target.id
			} else {
				b.focused = ""
				events = append(events, fixtureEvent{Type: "click", ID: target.id})
				switch target.id {
				case "issues", "docs", "launch":
					b.state = target.id
				case "save":
					b.state = "saved"
				}
				b.version++
			}
			break
		}
		if !hit {
			b.focused = ""
		}
	case "type":
		if b.focused == "name" {
			b.nameValue += action.Text
			b.state = "typed"
			b.version++
			events = append(events, fixtureEvent{Type: "input", ID: "name", Value: b.nameValue})
		}
	case "scroll":
		down := strings.Contains(strings.ToLower(action.Direction), "down") || action.Amount < 0
		next := false
		if down {
			next = true
		}
		if next != b.scrolled {
			b.scrolled = next
			b.version++
		}
	case "drag", "press", "open_url", "open_app":
		// Accepted no-ops on the fixture bridge.
	default:
		return ActionResult{}, fmt.Errorf("desktop: fixture bridge does not support action %q", action.Type)
	}
	b.mu.Unlock()
	for _, ev := range events {
		b.emit(ev)
	}
	return ActionResult{OK: true, Message: "fixture action executed"}, nil
}

func (b *FixtureBridge) emit(ev fixtureEvent) {
	if b.eventURL == "" {
		return
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	resp, err := b.client.Post(b.eventURL, "application/json", bytes.NewReader(data))
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

func (b *FixtureBridge) WaitForChange(ctx context.Context, req WaitRequest) (ChangeResult, error) {
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > 300*time.Millisecond {
		timeout = 300 * time.Millisecond
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	b.mu.Lock()
	startVersion := b.version
	b.mu.Unlock()
	select {
	case <-ctx.Done():
		return ChangeResult{}, ctx.Err()
	case <-timer.C:
		b.mu.Lock()
		changed := b.version != startVersion
		b.mu.Unlock()
		return ChangeResult{Changed: changed}, nil
	}
}

// ListElements exposes the fixture's controls through ElementInspector.
func (b *FixtureBridge) ListElements(ctx context.Context, window WindowInfo, limit int) ([]Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	targets := fixtureTargets(b.state, b.scrolled)
	b.mu.Unlock()
	if limit <= 0 || limit > 150 {
		limit = 150
	}
	out := make([]Element, 0, len(targets))
	for _, target := range targets {
		if len(out) >= limit {
			break
		}
		role := "button"
		name := strings.ToUpper(target.id[:1]) + target.id[1:]
		if target.kind == "input" {
			role = "textfield"
		}
		rect := Rect{
			X:      window.Rect.X + target.box[0],
			Y:      window.Rect.Y + target.box[1],
			Width:  target.box[2] - target.box[0],
			Height: target.box[3] - target.box[1],
		}
		out = append(out, Element{Role: role, Name: name, Rect: rect, Enabled: true, Source: "fixture"})
	}
	return out, nil
}

// ListWindows implements WindowLister for the fixture.
func (b *FixtureBridge) ListWindows(ctx context.Context) ([]WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []WindowInfo{fixtureWindow()}, nil
}
