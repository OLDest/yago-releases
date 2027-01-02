//go:build linux && !android

package zvuk

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"yago/internal/music"
)

// BrowserLogin opens a visible, isolated session only after the user requests
// sign-in. Chromium inherits two private pipes. No local server, debugging
// port, existing browser profile or browser-wide cookie access is needed.
func BrowserLogin(parent context.Context) (LoginResult, error) {
	for _, name := range []string{"google-chrome", "google-chrome-stable", "microsoft-edge", "microsoft-edge-stable", "chromium", "chromium-browser"} {
		if exe, err := exec.LookPath(name); err == nil && filepath.IsAbs(exe) {
			return linuxBrowserLogin(parent, exec.Command(exe))
		}
	}
	return LoginResult{}, errors.New("Для входа в Звук установите Google Chrome, Chromium или Microsoft Edge")
}

var errLoginWindow = errors.New("Окно входа закрыто или недоступно")

func linuxBrowserLogin(parent context.Context, cmd *exec.Cmd) (LoginResult, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	if ctx.Err() != nil {
		return LoginResult{}, linuxLoginCanceled(ctx)
	}
	dir, err := os.MkdirTemp("", "yago-zvuk-login-")
	if err != nil {
		return LoginResult{}, errors.New("Не удалось создать временный профиль для входа в Звук")
	}
	defer os.RemoveAll(dir)

	// Chromium reads requests on fd 3 and sends replies on fd 4.
	childRead, send, err := os.Pipe()
	if err != nil {
		return LoginResult{}, errLoginWindow
	}
	defer send.Close()
	receive, childWrite, err := os.Pipe()
	if err != nil {
		childRead.Close()
		return LoginResult{}, errLoginWindow
	}
	defer receive.Close()
	cmd.ExtraFiles = []*os.File{childRead, childWrite}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Args = append(cmd.Args, "--user-data-dir="+dir, "--guest", "--no-first-run",
		"--no-default-browser-check", "--disable-background-mode", "--remote-debugging-pipe", "--new-window", loginURL)
	err = cmd.Start()
	childRead.Close()
	childWrite.Close()
	if err != nil {
		return LoginResult{}, errors.New("Не удалось открыть браузер для входа в Звук")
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
	pipe := loginPipe{send: send, receive: receive, reader: bufio.NewReaderSize(receive, 128<<10)}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		result, err := pipe.profile()
		if ctx.Err() != nil {
			return LoginResult{}, linuxLoginCanceled(ctx)
		}
		if err != nil || result.Token != "" {
			return result, err
		}
		select {
		case <-ctx.Done():
			return LoginResult{}, linuxLoginCanceled(ctx)
		case <-tick.C:
		}
	}
}

func linuxLoginCanceled(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("Время входа в Звук истекло")
	}
	return errors.New("Вход в Звук отменён")
}

type loginPipe struct {
	send, receive *os.File
	reader        *bufio.Reader
	seq           int
}

// One bounded NUL-delimited request at a time. Neither browser diagnostics
// nor response bodies are surfaced in errors or written to a log.
func (p *loginPipe) call(method string, params any, session string, out any) error {
	p.seq++
	request := map[string]any{"id": p.seq, "method": method, "params": params}
	if session != "" {
		request["sessionId"] = session
	}
	data, err := json.Marshal(request)
	if err != nil {
		return errLoginWindow
	}
	deadline := time.Now().Add(8 * time.Second)
	if p.seq == 1 {
		deadline = time.Now().Add(25 * time.Second)
	}
	if p.send.SetWriteDeadline(deadline) != nil || p.receive.SetReadDeadline(deadline) != nil {
		return errLoginWindow
	}
	if _, err := p.send.Write(append(data, 0)); err != nil {
		return errLoginWindow
	}
	for {
		frame, err := p.reader.ReadSlice(0)
		if err != nil {
			return errLoginWindow
		}
		var reply struct {
			ID            int
			Result, Error json.RawMessage
		}
		if json.Unmarshal(frame[:len(frame)-1], &reply) != nil {
			return errLoginWindow
		}
		if reply.ID != p.seq {
			continue
		}
		if len(reply.Error) > 0 {
			return errors.New("Браузер отклонил запрос входа")
		}
		if out != nil && json.Unmarshal(reply.Result, out) != nil {
			return errLoginWindow
		}
		return nil
	}
}

func (p *loginPipe) profile() (LoginResult, error) {
	var targets struct {
		Items []struct {
			ID        string `json:"targetId"`
			Type, URL string
		} `json:"targetInfos"`
	}
	if err := p.call("Target.getTargets", struct{}{}, "", &targets); err != nil {
		return LoginResult{}, err
	}
	for _, target := range targets.Items {
		u, err := url.Parse(target.URL)
		if err != nil || target.Type != "page" || target.ID == "" || u.Scheme != "https" || u.User != nil || u.Host != "zvuk.com" {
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
		err = p.call("Runtime.evaluate", map[string]any{"expression": linuxProfileExpression, "awaitPromise": true, "returnByValue": true}, attach.ID, &result)
		_ = p.call("Target.detachFromTarget", map[string]string{"sessionId": attach.ID}, "", nil)
		if err != nil || len(result.Exception) > 0 || result.Result.Value == "" {
			continue
		}
		profile, err := ParseProfile([]byte(result.Result.Value))
		if err != nil {
			continue
		}
		if profile.Token == "" || len(profile.Token) > 8192 || strings.ContainsAny(profile.Token, "\r\n\x00") {
			return LoginResult{}, errors.New("Звук не выдал токен для входа")
		}
		name := profile.Name
		if name == "" {
			name = "Звук"
		}
		return LoginResult{Token: profile.Token, Account: music.Account{UID: ns(profile.ID), DisplayName: name, Login: "zvuk"}}, nil
	}
	return LoginResult{}, nil
}

// Check the origin again inside the page in case it navigated since getTargets.
// Only accept a token supplied by the authenticated Zvuk profile API itself.
const linuxProfileExpression = `(async()=>{
 if(location.origin!=="https://zvuk.com")return "";
 let confirmed="";
 for(const path of ["/api/v2/tiny/profile","/api/tiny/profile"]){
  try{
   const r=await fetch(path,{mode:"same-origin",credentials:"same-origin",redirect:"error",signal:AbortSignal.timeout(2500)});
   if(!r.ok)continue;
   const text=await r.text();if(text.length>65536)continue;
   const j=JSON.parse(text),p=j.result?.profile??j.result;
   if(p?.id==null||p.is_anonymous!==false)continue;
   confirmed=JSON.stringify({result:{id:p.id,name:p.name,is_anonymous:false,token:p.token}});
   if(p.token)break;
  }catch{}
 }
 return confirmed;
})()`
