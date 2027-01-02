package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/store"
)

func nextMTSLoginEvent(t *testing.T, u *UI) {
	t.Helper()
	select {
	case e := <-u.events:
		if e.mts == nil {
			t.Fatal("missing login result")
		}
		u.handle(e)
	case <-time.After(3 * time.Second):
		t.Fatal("login timeout")
	}
}

func testMTSLogin(t *testing.T) (*UI, mtsSignIn) {
	t.Helper()
	u := &UI{ctx: t.Context(), device: "fixture", events: make(chan event, 4)}
	login := mtsSignIn{
		open:  func(string) error { t.Error("unexpected browser"); return errors.New("test") },
		check: func(*mts.Client, context.Context) (music.Account, error) { return music.Account{UID: "mts-91"}, nil },
		load: func(k string) (music.Token, error) {
			if k != "fixture:mts" {
				t.Error("wrong credential slot")
			}
			return music.Token{}, store.ErrNoCredential
		},
		save: func(string, music.Token) error { t.Error("unexpected write"); return errors.New("test") },
	}
	return u, login
}

func confirmMTSBrowser(t *testing.T, u *UI) {
	t.Helper()
	p := u.mts.panel
	if p.stop != nil || p.field.Len() != 0 || p.field.ReadOnly {
		t.Fatal("login started before the user accepted the token notice")
	}
	var router input.Router
	p.browser.Click()
	u.updateMTS(layout.Context{Source: router.Source()})
	if p.stop == nil {
		t.Fatal("sign-in button did not launch authorization")
	}
}

func TestMTSFirstLoginAndRestore(t *testing.T) {
	u, login := testMTSLogin(t)
	var token music.Token
	var opened, checked, saved int
	login.check = func(*mts.Client, context.Context) (music.Account, error) {
		checked++
		return music.Account{UID: "mts-91"}, nil
	}
	login.open = func(url string) error {
		if url != "https://id.mts.ru/example" {
			t.Error("unexpected login destination")
		}
		opened++
		return nil
	}
	login.authorize = func(ctx context.Context, open func(string) error) (string, error) {
		return "fixture-grant", open("https://id.mts.ru/example")
	}
	login.save = func(k string, grant music.Token) error {
		if k != "fixture:mts" {
			t.Error("wrong credential slot")
		}
		token = grant
		saved++
		return nil
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	if opened != 0 {
		t.Fatal("opened before consent")
	}
	confirmMTSBrowser(t, u)
	nextMTSLoginEvent(t, u)
	p := u.mts.panel
	if saved != 0 || checked != 0 || u.mts.client != nil || p.field.Text() != "fixture-grant" || !p.field.ReadOnly || p.field.Mask == 0 || strings.Contains(p.message, "fixture-grant") {
		t.Fatal("provider result was used or disclosed before confirmation")
	}
	var router input.Router
	gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now()}
	p.reveal.Click()
	u.updateMTS(gtx)
	if p.field.Mask != 0 || p.field.Text() != "fixture-grant" || router.ClipboardRequested() {
		t.Fatal("could not review returned token without clipboard")
	}
	gtx.Now = gtx.Now.Add(16 * time.Second)
	u.updateMTS(gtx)
	if p.field.Mask == 0 || checked != 0 || saved != 0 {
		t.Fatal("preview was not hidden or was applied automatically")
	}
	p.submit.Click()
	u.updateMTS(gtx)
	nextMTSLoginEvent(t, u)
	if p.field.Len() != 0 || p.field.ReadOnly || saved != 1 || checked != 1 || opened != 1 || token.Service != "mts" || token.Access != "fixture-grant" || !u.mts.panel.saved || u.mts.account.UID != "mts-91" || u.mts.sessionOnly {
		t.Fatal("first login did not save validated MTS account")
	}
	u.mts.client.Close()
	u.mts = mtsState{}
	login.load = func(string) (music.Token, error) { return token, nil }
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	if saved != 1 || opened != 1 || u.mts.client == nil || u.mts.sessionOnly || u.mts.panel.field.Len() != 0 {
		t.Fatal("restore reopened browser or resaved grant")
	}
	u.mts.client.Close()
}

func TestMTSNoWebsiteWithoutReturnPath(t *testing.T) {
	u, login := testMTSLogin(t)
	opened := 0
	login.open = func(site string) error {
		opened++
		return nil
	}
	u.showMTS(login, false)
	u.mts.restoring, u.mts.panel = u.mts.panel, nil
	nextMTSLoginEvent(t, u)
	if opened != 0 || u.mts.panel != nil {
		t.Fatal("background restore opened a browser")
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	if opened != 0 || u.mts.client != nil || u.mts.panel.stop != nil || u.mts.panel.field.Mask == 0 {
		t.Fatal("unconfigured client opened a website or authenticated")
	}
	u.closeMTS()
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	var router input.Router
	u.mts.panel.browser.Click()
	u.updateMTS(layout.Context{Source: router.Source()})
	if opened != 0 {
		t.Fatal("unconfigured client opened a browser on retry")
	}
}

func TestMTSCloseDiscardsUnconfirmedGrant(t *testing.T) {
	u, login := testMTSLogin(t)
	login.authorize = func(context.Context, func(string) error) (string, error) {
		return "fixture-grant", nil
	}
	login.check = func(*mts.Client, context.Context) (music.Account, error) {
		t.Error("unconfirmed token reached account API")
		return music.Account{}, nil
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	confirmMTSBrowser(t, u)
	nextMTSLoginEvent(t, u)
	p := u.mts.panel
	if !p.field.ReadOnly || p.field.Len() == 0 {
		t.Fatal("missing confirmation")
	}
	u.closeMTS()
	if u.mts.client != nil || p.field.Len() != 0 || p.saved || u.mts.panel != nil {
		t.Fatal("closing review retained the grant")
	}
}

func TestMTSCancelledBrowserDoesNotCommit(t *testing.T) {
	u, login := testMTSLogin(t)
	login.authorize = func(ctx context.Context, _ func(string) error) (string, error) {
		<-ctx.Done()
		return "late-grant", nil
	}
	login.check = func(*mts.Client, context.Context) (music.Account, error) {
		t.Error("attempted verification after cancellation")
		return music.Account{}, nil
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	confirmMTSBrowser(t, u)
	u.closeMTS()
	nextMTSLoginEvent(t, u)
	if u.mts.client != nil || u.mts.panel != nil {
		t.Fatal("late callback attached account")
	}
}

func TestMTSRejectsWrongGrantAndPreservesSavedLogin(t *testing.T) {
	u, login := testMTSLogin(t)
	login.load = func(string) (music.Token, error) { return music.Token{Service: "mts", Access: "old-grant"}, nil }
	login.authorize = func(context.Context, func(string) error) (string, error) { return "wrong-grant", nil }
	login.check = func(*mts.Client, context.Context) (music.Account, error) {
		return music.Account{}, errors.New("access denied")
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	if !u.mts.panel.saved || u.mts.panel.stop != nil {
		t.Fatal("failed restore triggered login automatically")
	}
	confirmMTSBrowser(t, u)
	nextMTSLoginEvent(t, u)
	var router input.Router
	u.mts.panel.submit.Click()
	u.updateMTS(layout.Context{Source: router.Source()})
	nextMTSLoginEvent(t, u)
	if !u.mts.panel.saved || u.mts.client != nil || u.mts.panel.message != "access denied" {
		t.Fatal("wrong grant replaced original profile")
	}
}

func TestMTSManualLoginDoesNotAcceptSMSOrPhone(t *testing.T) {
	_, login := testMTSLogin(t)
	for _, value := range []string{"123456", "+7 (000) 000-00-00"} {
		r := &mtsResult{page: mtsPage{action: "login"}}
		login.run(t.Context(), "fixture:mts", value, r)
		if r.client != nil || r.err == nil {
			t.Fatal("sent phone or code to music API")
		}
	}
}

// Only the Gio router sees these fixtures. No system clipboard or real accounts.
func mtsTestPaste(text string) transfer.DataEvent {
	return transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser {
		return io.NopCloser(strings.NewReader(text))
	}}
}

func TestMTSPasteAndConfirm(t *testing.T) {
	u, login := testMTSLogin(t)
	var saved music.Token
	login.save = func(key string, token music.Token) error {
		if key != "fixture:mts" {
			t.Error("wrong credential slot")
		}
		saved = token
		return nil
	}
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	p := u.mts.panel
	var router input.Router
	gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops)}
	u.updateMTS(gtx)
	if router.ClipboardRequested() {
		t.Fatal("automatic clipboard read")
	}
	p.paste.Click()
	u.updateMTS(gtx)
	router.Frame(gtx.Ops)
	if !router.ClipboardRequested() {
		t.Fatal("missing clipboard read on click")
	}
	router.Queue(mtsTestPaste(" fixture-user-token\r\n"))
	u.updateMTS(gtx)
	if p.field.Text() != "fixture-user-token" || p.field.Mask == 0 || p.stop != nil || p.pasting ||
		strings.Contains(p.message, "fixture-user-token") || router.ClipboardRequested() {
		t.Fatal("paste was not a single, masked, local operation")
	}
	p.submit.Click()
	u.updateMTS(gtx)
	nextMTSLoginEvent(t, u)
	if !p.saved || saved.Access != "fixture-user-token" || saved.Service != "mts" || p.field.Text() != "" || p.field.Mask != 0 {
		t.Fatal("confirmation did not save the verified grant or clear the search field")
	}
	defer u.mts.client.Close()
	p.paste.Click()
	u.updateMTS(gtx)
	if router.ClipboardRequested() {
		t.Fatal("token import still active in catalogue")
	}
}

func TestMTSPasteRejectsOtherData(t *testing.T) {
	u, login := testMTSLogin(t)
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	p := u.mts.panel
	var router input.Router
	gtx := layout.Context{Source: router.Source()}
	for i, value := range []string{"", "123456", "+7 (000) 000-00-00", "https://example.invalid/", "one\ntwo", "ya_token=example", strings.Repeat("x", mts.MaxTokenBytes+1)} {
		p.paste.Click()
		u.updateMTS(gtx)
		if !router.ClipboardRequested() {
			t.Fatalf("no request on attempt %d", i)
		}
		router.Queue(mtsTestPaste(value))
		u.updateMTS(gtx)
		if p.pasting || p.field.Len() != 0 || p.message == "" || p.stop != nil {
			t.Fatalf("invalid clipboard value accepted on attempt %d", i)
		}
	}
}

func TestMTSPasteLateReply(t *testing.T) {
	u, login := testMTSLogin(t)
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	var router input.Router
	gtx := layout.Context{Source: router.Source()}
	p := u.mts.panel
	p.paste.Click()
	u.updateMTS(gtx)
	p.field.SetText("manual")
	router.Queue(mtsTestPaste("late-result"))
	u.updateMTS(gtx)
	if p.field.Text() != "manual" || p.pasting {
		t.Fatal("delayed paste replaced manual entry")
	}
	p.paste.Click()
	u.updateMTS(gtx)
	u.closeMTS()
	u.showMTS(login, true)
	nextMTSLoginEvent(t, u)
	router.Queue(mtsTestPaste("late-result"))
	u.updateMTS(gtx)
	if p.pasting || u.mts.panel.field.Len() != 0 || u.mts.panel.stop != nil {
		t.Fatal("previous paste affected a new login panel")
	}
}
