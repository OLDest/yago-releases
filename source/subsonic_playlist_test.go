package main

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"yago/internal/music"
	"yago/internal/subsonic"
)

func playlistUI(t *testing.T, server string) *UI {
	t.Helper()
	c, err := subsonic.New(server, "user", "test password")
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{ctx: t.Context(), events: make(chan event, 4), theme: newUITheme()}
	u.services.mode = "subsonic"
	u.services.enabled = true
	u.selectServer(&music.API{Backend: c})
	u.bindServiceMode()
	return u
}

func applyPlaylistResult(t *testing.T, u *UI, kind string) {
	t.Helper()
	select {
	case e := <-u.events:
		if e.kind != kind || e.err != nil {
			t.Fatal(e.kind, e.err)
		}
		u.handle(e)
	case <-time.After(3 * time.Second):
		t.Fatal("missing event", kind)
	}
}

func TestServerPlaylistConfirmAndKeepQueue(t *testing.T) {
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var fields string
		switch r.URL.Path {
		case "/rest/getPlaylists.view":
			fields = `,"playlists":{"playlist":[{"id":"p","name":"My","songCount":2}]}`
		case "/rest/getPlaylist.view":
			if writes.Load() == 0 {
				fields = `,"playlist":{"id":"p","name":"My","songCount":2,"entry":[{"id":"same","title":"First"},{"id":"same","title":"Second"}]}`
			} else {
				fields = `,"playlist":{"id":"p","name":"My","songCount":1,"entry":[{"id":"same","title":"First"}]}`
			}
		case "/rest/updatePlaylist.view":
			if r.URL.Query().Get("songIndexToRemove") != "1" {
				t.Error("wrong occurrence")
			}
			writes.Add(1)
		default:
			t.Errorf("unexpected method %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok"%s}}`, fields)
	}))
	defer srv.Close()
	u := playlistUI(t, srv.URL)
	u.load("playlists")
	applyPlaylistResult(t, u, "playlists")
	u.loadPlaylist(u.playlists[0])
	applyPlaylistResult(t, u, "tracks")
	if len(u.tracks) != 2 || u.editableServerPlaylist() == nil {
		t.Fatal("no playlist")
	}
	u.queue, u.current, u.index = u.tracks, u.tracks[0], 0
	u.actionsMenu()
	for _, x := range u.disc.entries {
		if x.Action == "server-list-remove" {
			t.Fatal("ambiguous removal allowed from player")
		}
	}
	u.trackMenu(u.tracks[1], true, 1)
	for _, x := range u.disc.entries {
		if x.Action == "server-list-remove" {
			u.menuAction(x)
			break
		}
	}
	f := u.disc.remote.form
	if f == nil || f.kind != "remove" || f.row != 1 || f.busy {
		t.Fatal("missing row confirmation")
	}
	u.submitPlaylistAction()
	u.submitPlaylistAction()
	applyPlaylistResult(t, u, "server-playlist-action")
	applyPlaylistResult(t, u, "tracks")
	if writes.Load() != 1 || len(u.tracks) != 1 || len(u.queue) != 2 || u.queue[1].Title != "Second" || u.current.Title != "First" || u.index != 0 {
		t.Fatal("duplicate request or queue changed")
	}
	p := *u.editableServerPlaylist()
	u.openPlaylistForm(&playlistForm{client: u.activeServer(), kind: "delete", playlist: p})
	u.navigateBack()
	if u.disc.remote.form != nil || writes.Load() != 1 || len(u.tracks) != 1 {
		t.Fatal("cancel did not preserve playlist")
	}
}

func TestServerPlaylistMultiProfileAndLayout(t *testing.T) {
	u := playlistUI(t, "https://first.example")
	second, err := subsonic.New("https://second.example", "server user", "secret")
	if err != nil {
		t.Fatal(err)
	}
	u.services.servers = []serverProfile{{api: u.api}, {api: &music.API{Backend: second}}}
	u.services.mode = "all"
	f := &playlistForm{client: u.activeServer(), kind: "create"}
	u.openPlaylistForm(f)
	if len(f.sources) != 2 {
		t.Fatal("no choice of server")
	}
	var router input.Router
	var ops op.Ops
	for _, size := range []image.Point{image.Pt(320, 200), image.Pt(360, 640), image.Pt(1024, 600)} {
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
		if u.layout(gtx).Size != size {
			t.Fatal(size)
		}
		router.Frame(&ops)
		ops.Reset()
		if len(f.sources) != 0 {
			f.choices[1].Click()
			u.update(gtx)
			if f.client != second || len(f.sources) != 0 {
				t.Fatal("wrong selected server")
			}
		}
		f.submit.Click()
		u.update(gtx)
		if f.message == "" || f.busy {
			t.Fatal("should reject empty name")
		}
	}
	u.closePlaylistForm()
	u.openPlaylistForm(&playlistForm{client: second, kind: "create", track: music.Track{ID: second.Identity().UID + "-c29uZw"}})
	if len(u.disc.remote.form.sources) != 0 || u.disc.remote.form.client != second {
		t.Fatal("track must stay on its own server")
	}
}

func TestServerPlaylistSecondWindowAndAndroidControls(t *testing.T) {
	const size = subsonic.PlaylistWindowSize
	var edited atomic.Bool
	first := strings.Repeat(`{"id":"first"},`, size)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var fields string
		switch r.URL.Path {
		case "/rest/getPlaylists.view":
			fields = fmt.Sprintf(`,"playlists":{"playlist":[{"id":"p","name":"Long","songCount":%d}]}`, size+1)
		case "/rest/getPlaylist.view":
			entries, count := first+`{"id":"last","title":"Last"}`, size+1
			if edited.Load() {
				entries, count = strings.TrimSuffix(first, ","), size
			}
			fields = fmt.Sprintf(`,"playlist":{"id":"p","name":"Long","songCount":%d,"entry":[%s]}`, count, entries)
		case "/rest/updatePlaylist.view":
			if r.URL.Query().Get("songIndexToRemove") != fmt.Sprint(size) || edited.Swap(true) {
				t.Error("wrong absolute index or repeated write")
			}
		default:
			t.Error("unexpected operation", r.URL.Path)
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok"%s}}`, fields)
	}))
	defer srv.Close()
	u := playlistUI(t, srv.URL)
	u.navigationEnabled = true
	u.shell.tab = "library"
	u.load("playlists")
	applyPlaylistResult(t, u, "playlists")
	u.loadPlaylist(u.playlists[0])
	applyPlaylistResult(t, u, "tracks")
	if !u.disc.view.More || len(u.tracks) != size {
		t.Fatal("missing second window")
	}
	u.fit.offset, u.fit.visible, u.fit.count = size-4, 4, size
	u.turnListPage(1)
	applyPlaylistResult(t, u, "tracks")
	if u.disc.view.More || len(u.tracks) != 1 || u.tracks[0].Title != "Last" {
		t.Fatal("wrong window")
	}
	if err := u.activeServer().AddPlaylistTrack(t.Context(), *u.editableServerPlaylist(), u.tracks[0].ID); err == nil || edited.Load() {
		t.Fatal("duplicate added beyond first window")
	}
	for _, bounds := range []image.Point{image.Pt(320, 480), image.Pt(1024, 280)} {
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(bounds)}
		u.phoneHeader(gtx)
		router.Frame(&ops)
		var found bool
		for _, n := range router.AppendSemantics(nil) {
			if len(n.Children) != 1 || n.Children[0].Desc.Label != "Переименовать" {
				continue
			}
			found = true
			b := n.Desc.Bounds
			if b.Empty() || !b.In(image.Rectangle{Max: bounds}) {
				t.Fatal("button clipped", b, bounds)
			}
			pos := f32.Pt(float32(b.Min.X+b.Max.X)/2, float32(b.Min.Y+b.Max.Y)/2)
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pos}, pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pos})
			ops.Reset()
			if !u.playlistToolbarInput(gtx) {
				t.Fatalf("touch missed bounds %v at %v", b, pos)
			}
			if f := u.disc.remote.form; f == nil || f.kind != "rename" || f.name.Text() != "Long" {
				t.Fatal("touch did not open rename", bounds)
			}
			u.navigateBack()
			break
		}
		if !found {
			t.Fatal("Android playlist toolbar missing", bounds)
		}
	}
	u.trackMenu(u.tracks[0], true, 0)
	for _, e := range u.disc.entries {
		if e.Action == "server-list-remove" {
			u.menuAction(e)
			break
		}
	}
	u.submitPlaylistAction()
	applyPlaylistResult(t, u, "server-playlist-action")
	applyPlaylistResult(t, u, "tracks")
	if !edited.Load() || u.disc.view.Page != 0 || u.disc.view.More || len(u.tracks) != size {
		t.Fatal("did not recover after emptying final window")
	}
}
