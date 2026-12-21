package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/layout"

	"yago/internal/audio"
	"yago/internal/music"
	"yago/internal/offline"
)

type autoDownloadFixture struct {
	music.Backend
	url string
}

// Stream supplies a loopback audio URL for both the player and the offline download manager.
func (f autoDownloadFixture) Stream(_ context.Context, track music.Track, _ music.Quality) (music.StreamInfo, error) {
	return music.StreamInfo{URL: f.url + "/" + string(track.ID), Codec: "mp3"}, nil
}

// TestAutoDownloadDuringPlayback checks that autosave uses the manual destination and respects the storage limit.
func TestAutoDownloadDuringPlayback(t *testing.T) {
	fixture := os.Getenv("YAGO_TEST_MP3")
	if fixture == "" {
		t.Skip("YAGO_TEST_MP3 required")
	}
	stat, err := os.Stat(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var requests [5]atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i, id := range []string{"off-by-default", "first", "second", "third", "off-again"} {
			if r.URL.Path == "/"+id {
				requests[i].Add(1)
				http.ServeFile(w, r, fixture)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	previousDir := stateDir
	stateDir = t.TempDir()
	t.Cleanup(func() { stateDir = previousDir })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	player := audio.New(filepath.Join(stateDir, "audio"), nil)
	defer player.Close()
	u := &UI{ctx: ctx, player: player, events: make(chan event, 64),
		api: &music.API{Backend: autoDownloadFixture{url: server.URL}}, index: -1, quality: music.High}
	u.initOffline()
	if u.off.manager == nil {
		t.Fatal(u.off.error)
	}
	defer u.off.manager.Close()
	limit := 2 * stat.Size()
	if err := u.off.library.SetLimit(limit); err != nil {
		t.Fatal(err)
	}
	destination, err := u.off.library.Create("Тестовая папка")
	if err != nil {
		t.Fatal(err)
	}
	u.refreshOffline()
	u.off.picking = true
	for i, playlist := range u.off.playlists {
		if playlist.ID == destination {
			u.off.rows[i].Click()
			u.offlineInputs(layout.Context{})
			break
		}
	}
	if u.off.target != destination {
		t.Fatal("manual download destination was not selected")
	}
	for _, id := range []music.ID{"off-by-default", "first", "second", "third", "off-again"} {
		u.queue = append(u.queue, music.Track{ID: id, Title: string(id)})
	}
	u.resetOrder(0)

	toggle := func(want bool) {
		t.Helper()
		u.offlineOptionAction(menuEntry{Action: "offline-download-toggle"})
		deadline := time.NewTimer(3 * time.Second)
		defer deadline.Stop()
		for u.off.savingAutoDownload {
			select {
			case e := <-u.events:
				if e.kind != "offline-download-setting" {
					continue
				}
				if e.err != nil {
					t.Fatal(e)
				}
				u.applyAutoDownloadSetting(e)
			case <-deadline.C:
				t.Fatal("setting did not persist")
			}
		}
		if u.off.autoDownload != want || loadAutoDownload() != want {
			t.Fatal("unexpected setting", want)
		}
	}
	pumpUntil := func(index int, wantRequests int32, wantIDs []music.ID) {
		t.Helper()
		u.start(index)
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			s := player.Snapshot()
			if s.ID == u.playID && s.Error != "" {
				t.Fatal(s.Error)
			}
			u.touchOffline()
			u.pollOffline()
			var gotIDs []music.ID
			var used int64
			for _, saved := range u.off.library.Tracks(destination) {
				gotIDs = append(gotIDs, saved.ID)
				_, details, err := u.off.library.Resolve(saved.ID)
				if err != nil {
					t.Fatal(err)
				}
				used += details.Size
			}
			if used > limit {
				t.Fatalf("limit exceeded: %d > %d", used, limit)
			}
			if s.ID == u.playID && s.Playing && s.Position >= 1.1 &&
				reflect.DeepEqual(gotIDs, wantIDs) && requests[index].Load() == wantRequests {
				p := u.off.manager.Snapshot()
				if !p.Active && p.Pending == 0 {
					t.Logf("%s: %d HTTP requests, downloaded tracks %v, %d/%d bytes", u.current.ID, wantRequests, gotIDs, used, limit)
					return
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("%s: requests=%d, progress=%+v, player=%+v", u.current.ID, requests[index].Load(), u.off.manager.Snapshot(), player.Snapshot())
	}
	if u.off.autoDownload || loadAutoDownload() {
		t.Fatal("automatic downloads should default to off")
	}
	pumpUntil(0, 1, nil)
	toggle(true)
	pumpUntil(1, 2, []music.ID{"first"})
	pumpUntil(2, 2, []music.ID{"first", "second"})
	pumpUntil(3, 2, []music.ID{"second", "third"})
	toggle(false)
	pumpUntil(4, 1, []music.ID{"second", "third"})
	if len(u.off.library.Tracks(offline.DefaultID)) != 0 {
		t.Fatal("autosave wrote to the default collection")
	}
	u.openOffline()
	for i, playlist := range u.off.playlists {
		if playlist.ID == destination {
			u.off.rows[i].Click()
			u.offlineInputs(layout.Context{})
			break
		}
	}
	if len(u.tracks) != 2 || u.tracks[0].ID != "second" || u.tracks[1].ID != "third" {
		t.Fatal("downloaded view does not show the retained tracks")
	}
}
