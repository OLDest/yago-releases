//go:build linux && !android

package zvuk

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
func TestLinuxBrowserFixture(t *testing.T) {
	mode := os.Getenv("YAGO_ZVUK_BROWSER_FIXTURE")
	if mode == "" {
		t.Skip("subprocess only")
	}
	args := strings.Join(os.Args, " ")
	if !strings.Contains(args, "--remote-debugging-pipe") || !strings.Contains(args, "--guest") || !strings.HasSuffix(args, loginURL) ||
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
			for _, u := range []string{"https://id.zvuk.com/", "https://zvuk.com.invalid/", "http://zvuk.com/", "https://other@zvuk.com/", "https://zvuk.com:444/"} {
				pages = append(pages, map[string]string{"type": "page", "targetId": "forbidden", "url": u})
			}
			pages = append(pages, map[string]string{"type": "worker", "targetId": "forbidden", "url": Origin}, map[string]string{"type": "page", "targetId": "ok", "url": Origin + "/account"})
			result = map[string]any{"targetInfos": pages}
		case 1:
			if req.Params.TargetID != "ok" || !req.Params.Flatten {
				t.Fatal("wrong login page")
			}
			result = map[string]string{"sessionId": "test-session"}
		case 2:
			if req.SessionID != "test-session" || req.Params.Expression != linuxProfileExpression || !req.Params.AwaitPromise || !req.Params.ReturnByValue {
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
			body, _ := json.Marshal(map[string]any{"result": map[string]any{"id": "42", "token": token, "name": "Listener", "is_anonymous": false}})
			result = map[string]any{"result": map[string]string{"value": string(body)}}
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

func TestLinuxBrowserLogin(t *testing.T) {
	for _, mode := range []string{"success", "missing-token", "unsafe-token", "long-token", "closed", "error", "too-large", "hang"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			cmd := exec.Command(os.Args[0], "-test.run=^TestLinuxBrowserFixture$", "--")
			cmd.Env = append(os.Environ(), "YAGO_ZVUK_BROWSER_FIXTURE="+mode)
			timeout := 4 * time.Second
			if mode == "hang" {
				timeout = 300 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			now := time.Now()
			result, err := linuxBrowserLogin(ctx, cmd)
			if mode == "success" {
				if err != nil || result.Account.UID != "zvuk-42" || result.Token != "fake-secret" || result.Account.DisplayName != "Listener" {
					t.Fatalf("profile not returned: %v", err)
				}
			} else if err == nil || result.Token != "" || strings.Contains(err.Error(), "fake-secret") {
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

func TestLinuxBrowserMissingOrCancelled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := BrowserLogin(t.Context()); err == nil || !strings.Contains(err.Error(), "Chromium") {
		t.Fatal("missing browser not explained")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLinuxBrowserFixture$", "--")
	if _, err := linuxBrowserLogin(ctx, cmd); err == nil || cmd.Process != nil {
		t.Fatal("launched after cancellation")
	}
}
