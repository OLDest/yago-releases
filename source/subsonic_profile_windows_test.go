package main

import (
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"yago/internal/music"
	"yago/internal/musify"
	"yago/internal/store"
)

func nextServerEvent(t *testing.T, u *UI, kind string) event {
	t.Helper()
	select {
	case e := <-u.events:
		if e.kind != kind || e.err != nil {
			t.Fatalf("expected %s, got %s (%v)", kind, e.kind, e.err)
		}
		return e
	case <-time.After(3 * time.Second):
		t.Fatal("no response for " + kind)
		return event{}
	}
}

func TestSubsonicProfileAndNavigation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := ""
		switch r.URL.Path {
		case "/rest/ping.view", "/rest/star.view", "/rest/unstar.view":
		case "/rest/search3.view":
			data = `,"searchResult3":{"album":[{"id":"a","name":"Test album"}]}`
		case "/rest/getPlaylists.view":
			data = `,"playlists":{"playlist":[]}`
		case "/rest/getAlbumList2.view":
			data = `,"albumList2":{"album":[{"id":"a","name":"Test album"}]}`
		case "/rest/getAlbum.view":
			data = `,"album":{"id":"a","song":[{"id":"t","title":"Test track","starred":"2026-01-01T00:00:00Z"}]}`
		case "/rest/getArtists.view":
			data = `,"artists":{"index":[{"artist":[{"id":"b","name":"Test artist"}]}]}`
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","version":"1.16.1"%s}}`, data)
	}))
	defer server.Close()
	u := serviceTestUI(t)
	u.events = make(chan event, 4)
	u.services.mode = "all"
	u.serviceAction("service-subsonic")
	f := u.services.serverForm
	if f == nil || !f.selectServer || f.secret.Mask == 0 {
		t.Fatal("missing direct server login")
	}
	f.server.SetText(server.URL)
	f.user.SetText("test")
	f.secret.SetText("test password")
	u.submitServerLogin()
	e := nextServerEvent(t, u, "subsonic-login")
	// A cancelled completion must not write to the system credential store.
	u.navigateBack()
	u.handle(e)
	if u.services.serverForm != nil || u.services.subsonic != nil {
		t.Fatal("late completion attached a cancelled account")
	}
	profiles, api, err := decodeServerProfiles(e.token, "")
	if err != nil || len(profiles) != 1 {
		t.Fatal("saved account unreadable")
	}
	account := profiles[0].client().Identity()
	if account.UID != e.account.UID || !music.IsSubsonic(account.UID) {
		t.Fatal("server identity did not survive restart")
	}
	u.services.restoring = 1
	u.services.mode = "subsonic"
	u.openAccountsMenu()
	u.handle(event{kind: "service-restored", featureID: u.services.authID, token: music.Token{Service: "subsonic"}, account: account, serverAPI: api})
	if u.api != api || u.waveAPI() != api || u.disc.menu != "profile-accounts" {
		t.Fatal("wrong selected source or accounts page lost on restore")
	}
	u.serviceAction("service-subsonic")
	if u.disc.menu != "library" {
		t.Fatal("missing library")
	}
	u.interfaceAction(menuEntry{Action: "server-albums", Label: "albums"})
	u.handle(nextServerEvent(t, u, "explore"))
	if u.page != "discovery" || len(u.disc.result.Albums) != 1 {
		t.Fatal("no album")
	}
	u.openExploreItem(0)
	u.handle(nextServerEvent(t, u, "explore"))
	if len(u.tracks) != 1 || !u.trackLiked(u.tracks[0]) {
		t.Fatal("expected one starred track")
	}
	u.navigationEnabled = true
	u.navigateInterface("search")
	u.editor.SetText("album")
	u.searchExplore()
	u.handle(nextServerEvent(t, u, "explore"))
	if u.page != "discovery" || len(u.disc.result.Albums) != 1 {
		t.Fatal("search did not return album")
	}
	u.openExploreItem(0)
	u.handle(nextServerEvent(t, u, "explore"))
	if len(u.tracks) != 1 || !u.disc.view.FromSearch {
		t.Fatal("phone search hides opened album")
	}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(360, 720))}
	u.layout(gtx)
	if u.fit.count != 1 {
		t.Fatal("missing phone album rows")
	}
	track := u.tracks[0]
	u.navigateBack()
	if u.disc.view.Kind != "search" || u.page != "discovery" {
		t.Fatal("back did not return to search results")
	}
	if u.historyOwner(track.ID) != account.UID || u.historyOwner("subsonic-other-t") != "" {
		t.Fatal("history leaks between profiles")
	}
	if err := store.RecordHistory(stateDir, account.UID, track, time.Now()); err != nil {
		t.Fatal(err)
	}
	u.loadExplore(exploreView{Kind: "history", Title: "History"})
	u.handle(nextServerEvent(t, u, "explore"))
	if len(u.tracks) != 1 || u.tracks[0].ID != track.ID {
		t.Fatal("server history missing")
	}
	u.trackMenu(track, true)
	radio := false
	for _, x := range u.disc.entries {
		if x.Action == "entity-radio" && x.Group == "track" && x.ID == track.ID {
			radio = true
		}
	}
	if !radio {
		t.Fatal("missing radio for server track")
	}
	u.serviceAction("service-all")
	if u.waveAPI() == nil || !u.serverVisible() || u.trackPlaybackAPI(track.ID) != api {
		t.Fatal("mixed source routing")
	}
	for _, want := range []bool{false, true} {
		u.likeTrack(track)
		u.handle(nextServerEvent(t, u, "moderated"))
		if u.disc.pending || u.trackLiked(track) != want {
			t.Fatalf("mixed library favorite should be %t", want)
		}
	}
	job := u.offlineJob(track, "test")
	if job.Resolve == nil {
		t.Fatal("no offline resolver")
	}
	info, err := job.Resolve(u.ctx, track, music.Normal)
	if err != nil || !strings.Contains(info.URL, "/rest/download.view?") {
		t.Fatal("wrong download endpoint")
	}
	u.interfaceAction(menuEntry{Action: "server-artists", Label: "artists"})
	u.handle(nextServerEvent(t, u, "explore"))
	if len(u.disc.result.Artists) != 1 || u.disc.result.Artists[0].Name != "Test artist" {
		t.Fatal("no artist")
	}
	u.disc.prefs.Tracks[track.ID] = true
	if err := u.saveServicePreferences(u.disc.prefs); err != nil {
		t.Fatal(err)
	}
	for _, uid := range u.historyOwners() {
		p, err := store.LoadPreferences(stateDir, uid)
		if err != nil || p.Tracks[track.ID] != (uid == account.UID) {
			t.Fatal("incorrect block owner")
		}
	}
}

func TestSubsonicKeepsOtherSourcesRadio(t *testing.T) {
	u := serviceTestUI(t)
	u.services = servicesUI{enabled: true, mode: "all", subsonic: &music.API{}, subsonicAccount: music.Account{UID: "subsonic-test"}}
	u.bindServiceMode()
	if u.waveAPI() == nil || !u.serverOnly() {
		t.Fatal("server wave unavailable")
	}
	u.services.musify = &music.Musify{Client: musify.New(http.DefaultClient, "test")}
	u.services.musify.Client.SetSession("test")
	u.bindServiceMode()
	if u.waveAPI() == nil || u.serverOnly() {
		t.Fatal("charts missing from mixed library")
	}
}

func TestSubsonicLoginLayout(t *testing.T) {
	for _, size := range []image.Point{image.Pt(320, 280), image.Pt(360, 640), image.Pt(1024, 600)} {
		u := serviceTestUI(t)
		u.openServerLogin()
		f := u.services.serverForm
		f.keyMode = size.Y < 300
		f.secret.SetText("secret")
		var ops op.Ops
		var router input.Router
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
		paint.Fill(&ops, bg)
		if d := u.layout(gtx); d.Size != size || f.secret.Mask == 0 || f.list.Position.Count == 0 {
			t.Fatalf("login layout failed at %v", size)
		}
		if out := os.Getenv("YAGO_POPUP_RENDER_DIR"); out != "" {
			if err := os.MkdirAll(out, 0700); err != nil {
				t.Fatal(err)
			}
			w, err := headless.NewWindow(size.X, size.Y)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.Frame(&ops); err != nil {
				w.Release()
				t.Fatal(err)
			}
			im := image.NewRGBA(image.Rectangle{Max: size})
			err = w.Screenshot(im)
			w.Release()
			if err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(out, fmt.Sprintf("server-%dx%d.png", size.X, size.Y)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, im)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		router.Frame(&ops)
		cx := float32(size.X) / 2
		y := float32(size.Y+min(size.Y, 480))/2 - 32
		tap := func(x float32) {
			pos := f32.Pt(x, y)
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pos}, pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pos})
			ops.Reset()
			u.update(gtx)
			u.layout(gtx)
			router.Frame(&ops)
		}
		tap(cx + 70)
		if f.message == "" || f.stop != nil {
			t.Fatalf("validation missing at %v", size)
		}
		tap(cx - 70)
		if u.services.serverForm != nil {
			t.Fatalf("back button failed at %v", size)
		}
	}
}
