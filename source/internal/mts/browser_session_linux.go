//go:build linux && !android

package mts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// SessionReady reports whether an isolated login window can be opened here.
func SessionReady() bool { return true }

// SessionLogin opens a visible, isolated session only after the user requests
// sign-in. Chromium inherits two private pipes. No local server, debugging
// port, existing browser profile or browser-wide cookie access is needed.
func SessionLogin(parent context.Context) (string, error) {
	for _, name := range []string{"google-chrome", "google-chrome-stable", "microsoft-edge", "microsoft-edge-stable", "chromium", "chromium-browser"} {
		if exe, err := exec.LookPath(name); err == nil && filepath.IsAbs(exe) {
			return linuxSessionLogin(parent, exec.Command(exe))
		}
	}
	return "", errSessionBrowser
}

func linuxSessionLogin(parent context.Context, cmd *exec.Cmd) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	if ctx.Err() != nil {
		return "", sessionCanceled(ctx)
	}
	dir, err := os.MkdirTemp("", "yago-mts-login-")
	if err != nil {
		return "", errors.New("Не удалось создать временный профиль для входа в МТС Музыку")
	}
	defer os.RemoveAll(dir)

	// Chromium reads requests on fd 3 and sends replies on fd 4.
	childRead, send, err := os.Pipe()
	if err != nil {
		return "", errSessionWindow
	}
	defer send.Close()
	receive, childWrite, err := os.Pipe()
	if err != nil {
		childRead.Close()
		return "", errSessionWindow
	}
	defer receive.Close()
	cmd.ExtraFiles = []*os.File{childRead, childWrite}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Args = append(cmd.Args, "--user-data-dir="+dir, "--guest", "--no-first-run",
		"--no-default-browser-check", "--disable-background-mode", "--remote-debugging-pipe", "--new-window", sessionLoginURL)
	err = cmd.Start()
	childRead.Close()
	childWrite.Close()
	if err != nil {
		return "", errors.New("Не удалось открыть браузер для входа в МТС Музыку")
	}
	defer func() {
		// Terminate only the new process group, including browser launchers.
		pid := cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		kill := time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		_ = cmd.Wait()
		kill.Stop()
	}()
	interrupt := context.AfterFunc(ctx, func() {
		send.Close()
		receive.Close()
	})
	defer interrupt()
	pipe := &sessionLoginPipe{send: send, receive: receive, reader: bufio.NewReaderSize(receive, 128<<10)}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		token, err := pipe.token()
		if ctx.Err() != nil {
			return "", sessionCanceled(ctx)
		}
		if err != nil || token != "" {
			if token != "" && validSessionToken(token) {
				return token, nil
			}
			if err != nil {
				return "", err
			}
			return "", errSessionNoToken
		}
		select {
		case <-ctx.Done():
			return "", sessionCanceled(ctx)
		case <-tick.C:
		}
	}
}

type sessionLoginPipe struct {
	send, receive *os.File
	reader        *bufio.Reader
	seq           int
}

// One bounded NUL-delimited request at a time. Neither browser diagnostics
// nor response bodies are surfaced in errors or written to a log.
func (p *sessionLoginPipe) call(method string, params any, session string, out any) error {
	p.seq++
	request := map[string]any{"id": p.seq, "method": method, "params": params}
	if session != "" {
		request["sessionId"] = session
	}
	data, err := json.Marshal(request)
	if err != nil {
		return errSessionWindow
	}
	deadline := time.Now().Add(8 * time.Second)
	if p.seq == 1 {
		deadline = time.Now().Add(25 * time.Second)
	}
	if p.send.SetWriteDeadline(deadline) != nil || p.receive.SetReadDeadline(deadline) != nil {
		return errSessionWindow
	}
	if _, err := p.send.Write(append(data, 0)); err != nil {
		return errSessionWindow
	}
	for {
		frame, err := p.reader.ReadSlice(0)
		if err != nil {
			return errSessionWindow
		}
		var reply struct {
			ID            int
			Result, Error json.RawMessage
		}
		if json.Unmarshal(frame[:len(frame)-1], &reply) != nil {
			return errSessionWindow
		}
		if reply.ID != p.seq {
			continue
		}
		if len(reply.Error) > 0 {
			return errors.New("Браузер отклонил запрос входа")
		}
		if out != nil && json.Unmarshal(reply.Result, out) != nil {
			return errSessionWindow
		}
		return nil
	}
}

func (p *sessionLoginPipe) token() (string, error) {
	var targets struct {
		Items []struct {
			ID        string `json:"targetId"`
			Type, URL string
		} `json:"targetInfos"`
	}
	if err := p.call("Target.getTargets", struct{}{}, "", &targets); err != nil {
		return "", err
	}
	for _, target := range targets.Items {
		u, err := url.Parse(target.URL)
		if err != nil || target.Type != "page" || target.ID == "" || u.Scheme != "https" || u.User != nil || u.Host != "music.mts.ru" {
			continue
		}
		var attach struct {
			ID string `json:"sessionId"`
		}
		if p.call("Target.attachToTarget", map[string]any{"targetId": target.ID, "flatten": true}, "", &attach) != nil || attach.ID == "" {
			continue
		}
		var result struct {
			Result    struct{ Value string }
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		err = p.call("Runtime.evaluate", map[string]any{"expression": sessionTokenExpression, "awaitPromise": true, "returnByValue": true}, attach.ID, &result)
		_ = p.call("Target.detachFromTarget", map[string]string{"sessionId": attach.ID}, "", nil)
		if err != nil || len(result.Exception) > 0 || result.Result.Value == "" {
			continue
		}
		return result.Result.Value, nil
	}
	return "", nil
}
