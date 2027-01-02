//go:build linux && !android

package mts

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A subprocess standing in for Chromium. It has no networking code, uses no
// installed browser and only accepts the expected isolated login sequence.
func TestMTSBrowserSessionFixture(t *testing.T) {
	mode := os.Getenv("YAGO_MTS_BROWSER_FIXTURE")
	if mode == "" {
		t.Skip("subprocess only")
	}
	args := strings.Join(os.Args, " ")
	if !strings.Contains(args, "--remote-debugging-pipe") || !strings.Contains(args, "--guest") || !strings.HasSuffix(args, sessionLoginURL) ||
		strings.Contains(args, "--remote-debugging-port") || strings.Contains(args, "--no-sandbox") {
		t.Fatal("unexpected browser flags")
	}
	var profile string
	for _, arg := range os.Args {
		if s, ok := strings.CutPrefix(arg, "--user-data-dir="); ok {
			profile = s
		}
	}
	info, err := os.Stat(profile)
	if err != nil || info.Mode().Perm()&0077 != 0 || filepath.Dir(profile) != os.TempDir() {
		t.Fatal("profile not private")
	}
	if err := os.WriteFile(filepath.Join(profile, "fixture"), []byte("private test data"), 0600); err != nil {
		t.Fatal(err)
	}
	in := bufio.NewReader(os.NewFile(3, "browser requests"))
	out := os.NewFile(4, "browser replies")
	if mode == "hang" {
		time.Sleep(10 * time.Second)
		return
	}
	if mode == "closed" {
		return
	}
	if mode == "too-large" {
		_, _ = out.Write(append([]byte(strings.Repeat("x", 130<<10)), 0))
		return
	}
	_, _ = out.Write([]byte("{\"method\":\"event\"}\x00"))
	for step, want := range []string{"Target.getTargets", "Target.attachToTarget", "Runtime.evaluate", "Target.detachFromTarget"} {
		frame, err := in.ReadBytes(0)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			ID                int
			Method, SessionID string
			Params            struct {
				TargetID, SessionID, Expression      string
				Flatten, AwaitPromise, ReturnByValue bool
			}
		}
		if json.Unmarshal(frame[:len(frame)-1], &req) != nil || req.Method != want {
			t.Fatalf("unexpected request %d", step)
		}
		var result any
		switch step {
		case 0:
			if mode == "error" {
				_, _ = out.Write([]byte("{\"id\":1,\"error\":{\"message\":\"fake-secret\"}}\x00"))
				return
			}
			var pages []map[string]string
			for _, u := range []string{"https://login.mts.ru/", "https://music.mts.ru.invalid/", "http://music.mts.ru/", "https://other@music.mts.ru/", "https://music.mts.ru:444/"} {
				pages = append(pages, map[string]string{"type": "page", "targetId": "forbidden", "url": u})
			}
			pages = append(pages, map[string]string{"type": "worker", "targetId": "forbidden", "url": "https://music.mts.ru"}, map[string]string{"type": "page", "targetId": "ok", "url": "https://music.mts.ru/account"})
			result = map[string]any{"targetInfos": pages}
		case 1:
			if req.Params.TargetID != "ok" || !req.Params.Flatten {
				t.Fatal("wrong login page")
			}
			result = map[string]string{"sessionId": "test-session"}
		case 2:
			if req.SessionID != "test-session" || req.Params.Expression != sessionTokenExpression || !req.Params.AwaitPromise || !req.Params.ReturnByValue {
				t.Fatal("unexpected session request")
			}
			token := "fake-secret"
			if mode == "missing-token" {
				token = ""
			}
			if mode == "unsafe-token" {
				token += "\n"
			}
			if mode == "long-token" {
				token = strings.Repeat("x", 8193)
			}
			result = map[string]any{"result": map[string]string{"value": token}}
		case 3:
			if req.Params.SessionID != "test-session" {
				t.Fatal("wrong detach")
			}
			result = struct{}{}
		}
		response, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
		if _, err := out.Write(append(response, 0)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMTSBrowserSessionLogin(t *testing.T) {
	for _, mode := range []string{"success", "missing-token", "unsafe-token", "long-token", "closed", "error", "too-large", "hang"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			cmd := exec.Command(os.Args[0], "-test.run=^TestMTSBrowserSessionFixture$", "--")
			cmd.Env = append(os.Environ(), "YAGO_MTS_BROWSER_FIXTURE="+mode)
			timeout := 4 * time.Second
			if mode == "hang" {
				timeout = 300 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			now := time.Now()
			token, err := linuxSessionLogin(ctx, cmd)
			if mode == "success" {
				if err != nil || token != "fake-secret" {
					t.Fatalf("token not returned: %v", err)
				}
			} else if err == nil || token != "" || strings.Contains(err.Error(), "fake-secret") {
				t.Fatal("unexpected success or unsanitized error")
			}
			if mode == "hang" && (!strings.Contains(err.Error(), "истекло") || time.Since(now) > 3*time.Second) {
				t.Fatal("timeout did not interrupt browser")
			}
			if cmd.ProcessState == nil || !cmd.ProcessState.Exited() && cmd.ProcessState.ExitCode() != -1 {
				t.Fatal("browser was not reaped")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("private profile leaked")
			}
		})
	}
}

func TestMTSBrowserSessionMissingOrCancelled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := SessionLogin(t.Context()); err == nil || !strings.Contains(err.Error(), "Edge") {
		t.Fatal("missing browser not explained")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMTSBrowserSessionFixture$", "--")
	if _, err := linuxSessionLogin(ctx, cmd); err == nil || cmd.Process != nil {
		t.Fatal("launched after cancellation")
	}
}
