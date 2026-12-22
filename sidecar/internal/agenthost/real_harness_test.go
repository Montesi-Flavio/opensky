package agenthost

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRealHarnessSmoke runs a real coding-agent CLI through the real Agent
// Host. It is skipped unless ICODE_DIVE_REAL_HARNESS names an installed adapter
// (claude, codex, opencode, gemini, qwen, cursor). It deliberately uses only a
// tiny read-only prompt in a temporary directory.
func TestRealHarnessSmoke(t *testing.T) {
	harnessID := strings.TrimSpace(os.Getenv("ICODE_DIVE_REAL_HARNESS"))
	if harnessID == "" {
		t.Skip("set ICODE_DIVE_REAL_HARNESS=claude|codex|opencode|gemini|qwen|cursor")
	}
	entry := os.Getenv("ICODE_DIVE_AGENT_HOST_ENTRY")
	if entry == "" {
		if absolute, err := filepath.Abs(filepath.Join("..", "..", "..", "agent-host", "dist", "index.js")); err == nil {
			entry = absolute
		}
	}
	if info, err := os.Stat(entry); err != nil || info.IsDir() {
		t.Skip("agent-host/dist/index.js is not built")
	}
	node := os.Getenv("ICODE_DIVE_AGENT_HOST_NODE")
	if node == "" {
		found, err := exec.LookPath("node")
		if err != nil {
			t.Skip("node is not available")
		}
		node = found
	}

	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	hostDir := filepath.Join(root, "agent-host")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	supervisor, err := NewSupervisor(Options{
		Dir:          hostDir,
		EntryPath:    entry,
		NodeRuntime:  node,
		BaseEnv:      os.Environ(),
		StartTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = supervisor.Shutdown(ctx)
		_ = supervisor.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	detections, err := supervisor.DetectHarnesses(ctx, harnessID)
	if err != nil {
		t.Fatalf("detect %s: %v", harnessID, err)
	}
	if len(detections) != 1 || detections[0].Status != "available" {
		t.Fatalf("harness %s is not available: %+v", harnessID, detections)
	}
	t.Logf("detected %s %s at %s", harnessID, detections[0].Version, detections[0].Command)

	mode := strings.TrimSpace(os.Getenv("ICODE_DIVE_REAL_MODE"))
	if mode == "" {
		mode = "read_only"
		if harnessID == "opencode" {
			// The OpenCode adapter currently exposes build/auto modes only.
			mode = "workspace_write"
		}
	}
	sessionID := "ses_real_smoke"
	prompt := strings.TrimSpace(os.Getenv("ICODE_DIVE_REAL_PROMPT"))
	if prompt == "" {
		prompt = "Reply with exactly the single word READY. Do not call any tools and do not modify any files."
	}
	created, err := supervisor.CreateOrAttach(ctx, CreateOrAttachParams{
		SessionID:      sessionID,
		Harness:        harnessID,
		Cwd:            workspace,
		Prompt:         prompt,
		PermissionMode: mode,
	})
	if err != nil {
		t.Fatalf("create %s: %v", harnessID, err)
	}
	t.Logf("started session=%s incarnation=%s pid=%d", created.SessionID, created.IncarnationID, created.Pid)

	followupPrompt := strings.TrimSpace(os.Getenv("ICODE_DIVE_REAL_FOLLOWUP_PROMPT"))
	followupStarted := false
	deadline := time.Now().Add(2 * time.Minute)
	for {
		snapshot, err := supervisor.SessionSnapshot(ctx, sessionID)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		if snapshot.Status == "completed" || snapshot.Status == "failed" || snapshot.Status == "cancelled" {
			var finalText string
			var errText string
			for _, event := range snapshot.Snapshot.Events {
				switch event.Payload.Kind {
				case "text_final":
					finalText = event.Payload.Text
				case "error":
					errText = event.Payload.Detail
				}
			}
			exitText := "nil"
			if snapshot.ExitCode != nil {
				exitText = fmt.Sprintf("%d", *snapshot.ExitCode)
			}
			nativeText := "nil"
			if snapshot.NativeSessionID != nil {
				nativeText = *snapshot.NativeSessionID
			}
			t.Logf("status=%s exitCode=%s nativeSessionId=%s final=%q error=%q", snapshot.Status, exitText, nativeText, finalText, errText)
			if snapshot.Error != nil && *snapshot.Error != "" {
				t.Logf("snapshot error: %s", *snapshot.Error)
			}
			if snapshot.Status != "completed" {
				t.Fatalf("real harness %s did not complete: status=%s error=%q", harnessID, snapshot.Status, errText)
			}
			if !followupStarted {
				if expect := strings.TrimSpace(os.Getenv("ICODE_DIVE_REAL_EXPECT_FILE")); expect != "" {
					path := filepath.Join(workspace, expect)
					content, err := os.ReadFile(path)
					if err != nil {
						t.Fatalf("expected file %s was not created: %v", expect, err)
					}
					t.Logf("created file %s: %q", expect, strings.TrimSpace(string(content)))
				}
			}
			if followupPrompt != "" && !followupStarted {
				if snapshot.NativeSessionID == nil || *snapshot.NativeSessionID == "" {
					t.Fatal("follow-up requested but no native session id was captured")
				}
				followupStarted = true
				deadline = time.Now().Add(2 * time.Minute)
				t.Logf("starting real follow-up resume with nativeSessionId=%s", *snapshot.NativeSessionID)
				resumed, err := supervisor.CreateOrAttach(ctx, CreateOrAttachParams{
					SessionID:       sessionID,
					Harness:         harnessID,
					Cwd:             workspace,
					Prompt:          followupPrompt,
					ResumeSessionID: *snapshot.NativeSessionID,
					PermissionMode:  mode,
				})
				if err != nil {
					t.Fatalf("resume %s: %v", harnessID, err)
				}
				t.Logf("resumed session=%s incarnation=%s pid=%d", resumed.SessionID, resumed.IncarnationID, resumed.Pid)
				time.Sleep(200 * time.Millisecond)
				continue
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for real harness %s; last status=%s", harnessID, snapshot.Status)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
