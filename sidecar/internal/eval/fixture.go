package eval

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed fixture.html
var fixtureFS embed.FS

// FixtureEvent is one interaction recorded by the fixture web page.
type FixtureEvent struct {
	Type  string    `json:"type"`
	ID    string    `json:"id"`
	Value string    `json:"value,omitempty"`
	At    time.Time `json:"at"`
}

// Format returns the canonical event string used in task expectations:
// "click:issues" or "input:name=Alice".
func (e FixtureEvent) Format() string {
	if e.Value == "" {
		return e.Type + ":" + e.ID
	}
	return e.Type + ":" + e.ID + "=" + e.Value
}

// FixtureServer serves a deterministic page whose DOM interactions are
// reported back to the evaluator for objective task verification.
type FixtureServer struct {
	listener net.Listener
	server   *http.Server

	mu         sync.Mutex
	events     []FixtureEvent
	ready      bool
	readyCh    chan struct{}
	once       sync.Once
	generation int
}

// StartFixtureServer starts the fixture server. Pass an empty addr or
// "127.0.0.1:0" for an ephemeral port.
func StartFixtureServer(addr string) (*FixtureServer, error) {
	if strings.TrimSpace(addr) == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	html, err := fixtureFS.ReadFile("fixture.html")
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	f := &FixtureServer{
		listener: ln,
		readyCh:  make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(html)
	})
	mux.HandleFunc("/api/ready", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		f.ready = true
		f.mu.Unlock()
		f.once.Do(func() { close(f.readyCh) })
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/event", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var ev FixtureEvent
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&ev); err != nil {
			http.Error(w, "invalid event", http.StatusBadRequest)
			return
		}
		ev.Type = strings.TrimSpace(ev.Type)
		ev.ID = strings.TrimSpace(ev.ID)
		if ev.Type == "" || ev.ID == "" {
			http.Error(w, "event type and id are required", http.StatusBadRequest)
			return
		}
		ev.At = time.Now().UTC()
		f.mu.Lock()
		f.events = append(f.events, ev)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.Reset()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		state := struct {
			Ready      bool           `json:"ready"`
			Events     []FixtureEvent `json:"events"`
			Generation int            `json:"generation"`
		}{
			Ready:      f.ready,
			Events:     append([]FixtureEvent(nil), f.events...),
			Generation: f.generation,
		}
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state)
	})
	f.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		_ = f.server.Serve(ln)
	}()
	return f, nil
}

// URL returns the fixture page URL.
func (f *FixtureServer) URL() string {
	return "http://" + f.listener.Addr().String() + "/"
}

// WaitReady waits until the fixture page has loaded in a browser.
func (f *FixtureServer) WaitReady(ctx context.Context) error {
	select {
	case <-f.readyCh:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("fixture page was not opened: %w", ctx.Err())
	}
}

// MarkReady marks the fixture page ready without a browser (used by the
// in-process fixture bridge).
func (f *FixtureServer) MarkReady() {
	f.mu.Lock()
	f.ready = true
	f.mu.Unlock()
	f.once.Do(func() { close(f.readyCh) })
}

// Reset clears recorded events without reloading the page.
func (f *FixtureServer) Reset() {
	f.mu.Lock()
	f.events = nil
	f.generation++
	f.mu.Unlock()
}

// Events returns a copy of recorded events.
func (f *FixtureServer) Events() []FixtureEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FixtureEvent(nil), f.events...)
}

// Ready reports whether the page has called /api/ready.
func (f *FixtureServer) Ready() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ready
}

// Close shuts down the fixture server.
func (f *FixtureServer) Close() {
	if f == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = f.server.Shutdown(ctx)
	_ = f.listener.Close()
}

// OpenBrowser opens rawURL with the operating system's default handler, or an
// isolated browser profile when ICODE_DIVE_EVAL_BROWSER is set.
func OpenBrowser(rawURL string) error {
	if browser := strings.TrimSpace(os.Getenv("ICODE_DIVE_EVAL_BROWSER")); browser != "" {
		profile, err := os.MkdirTemp("", "icode-dive-eval-browser-*")
		if err != nil {
			return err
		}
		args := []string{
			"--user-data-dir=" + profile,
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-extensions",
			"--disable-sync",
			"--disable-background-networking",
			"--disable-features=Translate,TranslateUI,MediaRouter",
			"--lang=en-US",
			"--accept-lang=en-US",
			"--window-size=1280,758",
			"--window-position=40,40",
			"--app=" + rawURL,
		}
		cmd := exec.Command(browser, args...)
		if err := cmd.Start(); err != nil {
			_ = os.RemoveAll(profile)
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "darwin":
		return exec.Command("open", rawURL).Start()
	case "linux":
		return exec.Command("xdg-open", rawURL).Start()
	default:
		return errors.New("open-browser is not supported on " + runtime.GOOS)
	}
}

// FocusFixtureWindow brings a window whose title contains the fixture title to
// the foreground on Windows. It is a no-op elsewhere.
func FocusFixtureWindow() {
	if runtime.GOOS != "windows" {
		return
	}
	script := `Add-Type @"
using System;
using System.Runtime.InteropServices;
public class ICodeDiveWinFocus {
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
  [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr hWnd);
}
"@
Get-Process chrome -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowTitle -like '*iCode Dive Fixture*' } | ForEach-Object {
  [ICodeDiveWinFocus]::ShowWindow($_.MainWindowHandle, 9) | Out-Null
  [ICodeDiveWinFocus]::BringWindowToTop($_.MainWindowHandle) | Out-Null
  [ICodeDiveWinFocus]::SetForegroundWindow($_.MainWindowHandle) | Out-Null
}`
	_ = exec.Command("powershell", "-NoProfile", "-Command", script).Run()
}
