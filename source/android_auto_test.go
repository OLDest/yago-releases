//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"yago/internal/music"
	"yago/internal/subsonic"
)

type autoBackend struct {
	music.Backend
	tracks          []music.Track
	owner, playlist music.ID
}

func (b *autoBackend) Stream(context.Context, music.Track, music.Quality) (music.StreamInfo, error) {
	return music.StreamInfo{}, errors.New("offline test resolver")
}

func (b *autoBackend) Likes(context.Context, music.ID) ([]music.Track, error) { return b.tracks, nil }
func (b *autoBackend) Playlist(_ context.Context, owner, id music.ID) ([]music.Track, error) {
	b.owner, b.playlist = owner, id
	return b.tracks, nil
}
func autoTestRequest(t *testing.T, u *UI, target autoTarget, play bool) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"request": "test", "id": autoID(target), "play": play})
	if !u.autoCommand("auto:" + string(b)) {
		t.Fatal("command rejected")
	}
}
func autoTestComplete(t *testing.T, u *UI) {
	t.Helper()
	select {
	case f := <-u.up.events:
		f()
	case <-time.After(2 * time.Second):
		t.Fatal("car request stalled")
	}
}
func TestAutoIDsPreserveOwnerAndProvider(t *testing.T) {
	want := autoTarget{Kind: "playlist", Owner: "zvuk-owner/中文", ID: "zvuk-12:3", Track: "zvuk-34"}
	got, e := autoDecode(autoID(want))
	if e != nil || got != want {
		t.Fatal(got, e)
	}
	for _, id := range []string{"", "!", autoID(autoTarget{Kind: "unknown"}), autoID(autoTarget{Kind: "album", ID: "foreign"}),
		autoID(autoTarget{Kind: "likes", Page: -1}), autoID(autoTarget{Kind: "likes", Page: 1001}), autoID(autoTarget{Kind: "likes", Offset: 1}), strings.Repeat("x", autoMaxID+1)} {
		if _, e := autoDecode(id); e == nil {
			t.Fatal("accepted invalid ID", id)
		}
	}
}

func autoTestTarget(t *testing.T, item autoItem) autoTarget {
	t.Helper()
	target, err := autoDecode(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func autoTestChildren(t *testing.T, u *UI, item autoItem) []autoItem {
	t.Helper()
	target := autoTestTarget(t, item)
	c := u.autoCatalog(target)
	if c.api == nil {
		t.Fatalf("missing catalog for %s", target.Kind)
	}
	items, queue, err := c.load(t.Context(), target, false)
	if err != nil || len(items) == 0 || len(queue) > 0 {
		t.Fatalf("loading %s: %v (%d rows, %d queued)", target.Kind, err, len(items), len(queue))
	}
	return items
}

func TestAutoNavidromeCatalogAndSelection(t *testing.T) {
	// A catalog-only fixture. No audio or external service is involved.
	songs := make([]string, music.PageSize+2)
	for i := range songs {
		songs[i] = fmt.Sprintf(`{"id":"%d","title":"Track %d","artist":"Singer"}`, i, i)
	}
	rows := strings.Join(songs, ",")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data string
		switch r.URL.Path {
		case "/rest/getArtists.view":
			data = `"artists":{"index":[{"artist":[{"id":"s","name":"Singer"}]}]}`
		case "/rest/getAlbumList2.view":
			data = `"albumList2":{"album":[{"id":"a","name":"Record"}]}`
		case "/rest/getArtist.view":
			data = `"artist":{"album":[{"id":"a","name":"Record","songCount":42}]}`
		case "/rest/getAlbum.view":
			data = `"album":{"song":[` + rows + `]}`
		case "/rest/getPlaylists.view":
			data = `"playlists":{"playlist":[{"id":"p","name":"List"}]}`
		case "/rest/getPlaylist.view":
			data = `"playlist":{"id":"p","entry":[` + rows + `]}`
		case "/rest/getStarred2.view":
			data = `"starred2":{"song":[` + rows + `]}`
		default:
			t.Errorf("unexpected API call: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","version":"1.16.1",%s}}`, data)
	}))
	defer server.Close()
	u := serviceTestUI(t)
	u.services = servicesUI{enabled: true, mode: "subsonic"}
	for _, user := range []string{"first", "second"} {
		client, err := subsonic.New(server.URL, user, "test-only")
		if err != nil {
			t.Fatal(err)
		}
		u.services.servers = append(u.services.servers, serverProfile{api: &music.API{Backend: client}})
	}
	u.selectServer(u.services.servers[0].api)
	u.updateServerGroup()
	u.api, u.account = u.services.subsonic, u.services.subsonicAccount
	root := u.autoRoot()
	if len(root) != 4 {
		t.Fatal(root)
	}
	for _, item := range root {
		if item.Playable {
			t.Fatal("root must contain only browsable tabs")
		}
	}
	sections := autoTestChildren(t, u, root[3])
	if len(sections) != 2 {
		t.Fatal(sections)
	}
	album := autoTestChildren(t, u, sections[0])[0]
	artist := autoTestChildren(t, u, sections[1])[0]
	playlist := autoTestChildren(t, u, root[2])[0]
	for _, entry := range []autoItem{album, artist, playlist, root[1]} {
		first := autoTestChildren(t, u, entry)
		if len(first) != music.PageSize+2 || !first[0].Playable || first[len(first)-1].Playable {
			t.Fatalf("%s: wrong first page", entry.Title)
		}
		second := autoTestChildren(t, u, first[len(first)-1])
		if len(second) != 3 || second[1].Title != "Track 40" || !second[2].Playable {
			t.Fatal(entry.Title, second)
		}
		target := autoTestTarget(t, second[2])
		_, tracks, err := u.autoCatalog(target).load(t.Context(), target, true)
		if err != nil || len(tracks) != 2 || target.Page != 1 || target.Track != tracks[1].ID || !u.activeServer().Owns(tracks[1].ID) {
			t.Fatalf("%s: wrong queue for selected track: %v", entry.Title, err)
		}
	}
	u.services.mode = "all"
	combined := autoTestChildren(t, u, sections[0])
	if len(combined) != 2 || combined[0].ID == combined[1].ID {
		t.Fatal("different servers collapsed", combined)
	}
	fromSecond := autoTestTarget(t, combined[1])
	if u.autoCatalog(fromSecond).server != u.services.servers[1].client() {
		t.Fatal("wrong server selected from mixed library")
	}
	u.services.mode = "subsonic"
	if u.autoCatalog(fromSecond).api != nil {
		t.Fatal("stale second server accessible in single-server mode")
	}
	u.services.mode = "yandex"
	if len(u.autoRoot()) != 3 || u.autoCatalog(autoTestTarget(t, album)).api != nil {
		t.Fatal("server exposed in unrelated profile")
	}
}

type autoPagedLikes struct {
	autoBackend
	requested int
}

func (b *autoPagedLikes) LikesPage(_ context.Context, _ music.ID, page int) ([]music.Track, bool, error) {
	b.requested = page
	return b.tracks, page == 0, nil
}

func TestAutoMixedPagesBoundPayloadAndPlayThroughController(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoPagedLikes{}
	title := strings.Repeat("🎵", 4000)
	for i := 0; i < 2*music.PageSize; i++ {
		b.tracks = append(b.tracks, music.Track{ID: music.ID(fmt.Sprint(i)), Title: title, Artists: []music.Named{{Name: title}}})
	}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	first := autoTestChildren(t, u, u.autoRoot()[1])
	raw, _ := json.Marshal(first)
	if len(first) != music.PageSize+2 || len(raw) > 100000 || !utf8.ValidString(first[1].Title) || len(first[1].Title) > 500 {
		t.Fatal("unbounded car payload", len(raw))
	}
	second := autoTestChildren(t, u, first[len(first)-1])
	if b.requested != 0 || autoTestTarget(t, second[1]).Track != "40" {
		t.Fatal("skipped part of mixed page")
	}
	third := autoTestChildren(t, u, second[len(second)-1])
	if b.requested != 1 || autoTestTarget(t, third[1]).Offset != 0 {
		t.Fatal("did not request next provider page")
	}
	autoTestRequest(t, u, autoTestTarget(t, second[2]), true)
	autoTestComplete(t, u)
	if len(u.queue) != music.PageSize || u.current.ID != "41" || u.index != 1 || u.current.Title != title {
		t.Fatal("selected item did not reach the original player with full metadata")
	}
}
func TestAutoBrowsePreservesCurrentQueue(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "new", Title: "New"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "playing"}}
	u.session = "existing-wave"
	u.isWave = true
	autoTestRequest(t, u, autoTarget{Kind: "likes"}, false)
	autoTestComplete(t, u)
	if len(u.queue) != 1 || u.queue[0].ID != "playing" || !u.isWave || u.session != "existing-wave" {
		t.Fatal("browsing changed playback")
	}
}
func TestAutoPlaylistUsesOwnerAndRejectsStalePlay(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "new"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "old"}}
	autoTestRequest(t, u, autoTarget{Kind: "playlist", Owner: "other-owner", ID: "list"}, true)
	u.autoSequence++ // A newer transport command wins over an in-flight load.
	autoTestComplete(t, u)
	if b.owner != "other-owner" || b.playlist != "list" || u.queue[0].ID != "old" {
		t.Fatal("routing or stale selection", b, u.queue)
	}
}
func TestAutoAccountSwitchRejectsResult(t *testing.T) {
	u := serviceTestUI(t)
	u.services.enabled = false
	u.api = &music.API{Backend: &autoBackend{tracks: []music.Track{{ID: "new"}}}}
	u.up.events = make(chan func(), 4)
	u.queue = []music.Track{{ID: "old"}}
	autoTestRequest(t, u, autoTarget{Kind: "likes"}, true)
	u.account.UID = "different"
	autoTestComplete(t, u)
	if u.queue[0].ID != "old" {
		t.Fatal("previous account changed queue")
	}
}

func TestAutoTrackRequestCancelsPendingWaveAndPreservesQueueIfBlocked(t *testing.T) {
	u := serviceTestUI(t)
	u.services.enabled = false
	u.api = &music.API{Backend: &autoBackend{tracks: []music.Track{{ID: "blocked"}}}}
	u.up.events = make(chan func(), 4)
	u.disc.prefs.Tracks = map[music.ID]bool{"blocked": true}
	u.queue = []music.Track{{ID: "playing"}}
	u.autoWaveRequest = "play:1"
	cancelled := false
	u.libraryCancel = func() { cancelled = true }
	autoTestRequest(t, u, autoTarget{Kind: "likes", Track: "blocked"}, true)
	autoTestComplete(t, u)
	if !cancelled || u.autoWaveRequest != "" || u.queue[0].ID != "playing" {
		t.Fatal("blocked selection replaced playback or left a stale wave request")
	}
}

func TestAutoPauseCancelsPendingWave(t *testing.T) {
	u := serviceTestUI(t)
	cancelled := false
	u.libraryCancel = func() { cancelled = true }
	u.autoWaveRequest = "play:1"
	generation := u.gen
	u.mediaCommand("pause")
	if !cancelled || u.autoWaveRequest != "" || u.gen <= generation {
		t.Fatal("paused car wave could still start playback")
	}
}

func TestAutoSelectedTrackStartsSharedQueue(t *testing.T) {
	u := serviceTestUI(t)
	b := &autoBackend{tracks: []music.Track{{ID: "first"}, {ID: "selected"}}}
	u.services.enabled = false
	u.api = &music.API{Backend: b}
	u.up.events = make(chan func(), 4)
	u.queueOffline = true
	autoTestRequest(t, u, autoTarget{Kind: "playlist", Owner: "owner", ID: "list", Track: "selected"}, true)
	autoTestComplete(t, u)
	if len(u.queue) != 2 || u.current.ID != "selected" || u.index != 1 || u.queueOffline || u.isWave || u.playID == 0 {
		t.Fatal("selected track did not reach shared player", u.current, u.index, u.playID)
	}
}
