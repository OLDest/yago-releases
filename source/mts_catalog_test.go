package main

import (
	"context"
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"yago/internal/mts"
	"yago/internal/music"
)

func TestMTSCatalogKeepsOriginalProfileAndQueue(t *testing.T) {
	original := &music.API{}
	u := &UI{ctx: t.Context(), api: original, account: music.Account{UID: "123"}, queue: []music.Track{{ID: "song"}}}
	for _, open := range []func(){u.libraryMenu, u.accountsMenu} {
		open()
		if !slices.ContainsFunc(u.disc.entries, func(m menuEntry) bool { return m.Action == "mts-catalog" }) {
			t.Fatal("catalogue not reachable", u.disc.menu)
		}
	}
	p := &mtsPanel{}
	u.mts.panel = p
	u.finishMTS(&mtsResult{panel: p, page: mtsPage{action: "login"}, client: mts.New("test"), account: music.Account{UID: "mts-42"}})
	if u.mts.client == nil || !u.mts.sessionOnly || u.mts.account.UID != "mts-42" || p.field.Mask != 0 {
		t.Fatal("login did not open catalogue")
	}
	u.handle(event{mts: &mtsResult{panel: p, page: mtsPage{action: "search", tracks: []music.Track{{ID: "mts-123"}}, more: true}}})
	if len(p.rows) != 1 || !p.data.more {
		t.Fatal("missing result")
	}
	ctx, cancel := context.WithCancel(t.Context())
	p.stop = cancel
	u.navigateBack()
	if ctx.Err() == nil || u.mts.panel != nil {
		t.Fatal("request still active")
	}
	u.openMTS()
	u.handle(event{mts: &mtsResult{panel: p, page: mtsPage{action: "logout"}}})
	if u.mts.panel == nil || u.mts.client == nil || len(u.mts.panel.rows) > 0 {
		t.Fatal("stale reply affected new panel")
	}
	u.events = make(chan event, 1)
	u.loadMTS("logout", 0, music.Playlist{})
	u.closeMTS()
	select {
	case e := <-u.events:
		u.handle(e)
	case <-time.After(3 * time.Second):
		t.Fatal("logout timeout")
	}
	if u.mts.client != nil || u.mts.panel != nil || u.account.UID != "123" || u.api != original || len(u.queue) != 1 || u.queue[0].ID != "song" {
		t.Fatal("session isolation failed")
	}
}

func TestMTSCompactLayouts(t *testing.T) {
	u := &UI{ctx: t.Context(), theme: material.NewTheme()}
	p := &mtsPanel{list: layout.List{Axis: layout.Vertical}}
	u.mts.panel = p
	for _, state := range []string{"login", "likes", "playlists"} {
		switch state {
		case "likes":
			u.mts.client = mts.New("test")
			defer u.mts.client.Close()
			u.finishMTS(&mtsResult{panel: p, page: mtsPage{action: state, tracks: []music.Track{{ID: "mts-2", Title: "Тестовый трек"}}, more: true}})
		case "playlists":
			u.finishMTS(&mtsResult{panel: p, page: mtsPage{action: state, playlists: []music.Playlist{{Title: "Мой плейлист"}}}})
		}
		for _, size := range []image.Point{image.Pt(320, 230), image.Pt(360, 720), image.Pt(1080, 600)} {
			var ops op.Ops
			var router input.Router
			gtx := layout.Context{Source: router.Source(), Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
			u.update(gtx)
			if d := u.layout(gtx); d.Size != size {
				t.Errorf("layout %s: %v, want %v", state, d.Size, size)
			}
		}
	}
}

func TestMTSPasteButtonHitArea(t *testing.T) {
	for _, width := range []int{320, 360, 1080} {
		u, login := testMTSLogin(t)
		u.theme = newUITheme()
		u.showMTS(login, true)
		nextMTSLoginEvent(t, u)
		p := u.mts.panel
		p.saved = true // leave room for the sign-out button on small screens
		var router input.Router
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(width, 230))}
		frame := func() {
			gtx.Ops.Reset()
			u.update(gtx)
			u.layout(gtx)
			router.Frame(gtx.Ops)
		}
		frame()
		pt := f32.Pt(float32(max(0, width-680)/2+50), 110)
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pt},
			pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pt})
		frame()
		if !router.ClipboardRequested() {
			t.Fatalf("paste button unreachable at width %d", width)
		}
		router.Queue(mtsTestPaste("ui-fixture"))
		frame()
		if p.field.Text() != "ui-fixture" || p.stop != nil {
			t.Fatalf("paste failed at width %d", width)
		}
	}
}

func TestMTSReviewOnPhone(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		u, login := testMTSLogin(t)
		u.theme = newUITheme()
		login.authorize = func(context.Context, func(string) error) (string, error) {
			return "test-music-grant", nil
		}
		login.save = func(_ string, grant music.Token) error {
			if grant.Access != "test-music-grant" || grant.Service != "mts" {
				t.Error("wrong credential")
			}
			return nil
		}
		u.showMTS(login, true)
		nextMTSLoginEvent(t, u)
		p := u.mts.panel
		var router input.Router
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(),
			Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
			Constraints: layout.Exact(image.Pt(int(320*scale), int(480*scale)))}
		frame := func() {
			gtx.Ops.Reset()
			u.update(gtx)
			u.layout(gtx)
			router.Frame(gtx.Ops)
		}
		tap := func(x, y float32) {
			pt := f32.Pt(x*scale, y*scale)
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pt},
				pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pt})
			frame()
		}
		frame()
		if p.stop != nil || len(u.events) != 0 {
			t.Fatal("opening the panel bypassed the token notice")
		}
		tap(50, 124)
		if p.stop == nil {
			t.Fatalf("sign-in unreachable after token notice at scale %g", scale)
		}
		nextMTSLoginEvent(t, u)
		frame()
		tap(50, 110)
		if p.field.Mask != 0 || p.stop != nil || router.ClipboardRequested() {
			t.Fatalf("review unavailable at scale %g", scale)
		}
		tap(265, 70)
		if p.stop == nil || p.field.Len() != 0 {
			t.Fatalf("apply unreachable at scale %g", scale)
		}
		nextMTSLoginEvent(t, u)
		if !p.saved || u.mts.client == nil {
			t.Fatal("account not connected")
		}
		u.mts.client.Close()
	}
}
