package subsonic

import (
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"yago/internal/music"
)

// Use identical server-local IDs everywhere: tests must distinguish the
// selected account, including when a different server has a matching ID.
type groupProbe struct {
	*Client
	failed atomic.Bool
	calls  atomic.Int32
}

func newGroupProbe(t *testing.T) *groupProbe {
	t.Helper()
	p := new(groupProbe)
	p.Client = fixture(t, func(method string, q url.Values) string {
		p.calls.Add(1)
		if p.failed.Load() {
			return `"status":"failed","error":{"code":50}`
		}
		const song = `{"id":"song","title":"Test","albumId":"record"}`
		switch method {
		case "search3":
			if q.Get("query") != "Test" {
				t.Error("wrong search query")
			}
			return `"searchResult3":{"song":[` + song + `]}`
		case "getPlaylists":
			return `"playlists":{"playlist":[{"id":"pl","name":"Test","songCount":1}]}`
		case "getPlaylist":
			if q.Get("id") != "pl" {
				t.Error("wrong playlist ID")
			}
			return `"playlist":{"id":"pl","name":"Test","songCount":1,"entry":[` + song + `]}`
		case "getStarred2":
			return `"starred2":{"song":[` + song + `]}`
		case "getGenres":
			return `"genres":{"genre":[{"value":"Rock"}]}`
		case "getRandomSongs":
			if q.Get("genre") != "Rock" || q.Has("id") || q.Has("seed") {
				t.Error("unexpected random wave query")
			}
			return `"randomSongs":{"song":[` + song + `]}`
		case "getSimilarSongs2":
			if q.Get("id") != "song" || q.Has("genre") {
				t.Error("wrong similarity query")
			}
			return `"similarSongs2":{"song":[{"id":"related"}]}`
		case "getSong", "star", "unstar":
			if q.Get("id") != "song" {
				t.Error("wrong song ID")
			}
			if method == "getSong" {
				return `"song":` + song
			}
			return ""
		}
		t.Error("unexpected API call", method)
		return ""
	})
	return p
}

func groupServices(a, b *groupProbe) (*Group, *music.Services) {
	g := NewGroup([]*Client{a.Client, b.Client})
	return g, &music.Services{Subsonic: &music.API{Backend: g}, SubsonicAccount: g.Identity()}
}

func TestGroupMixedWaveKeepsServersSeparate(t *testing.T) {
	ctx := t.Context()
	a, b := newGroupProbe(t), newGroupProbe(t)
	g, s := groupServices(a, b)
	options, err := g.WaveOptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var defaults, rocks int
	for _, v := range options {
		if v.Seed == "" {
			defaults++
		}
		if v.Seed == "subsonic:genre:Rock" {
			rocks++
		}
	}
	if defaults != 2 || rocks != 1 {
		t.Fatal("lost empty settings or duplicate genre", options)
	}
	seeds := []string{"user:onyourwave", "zvuk:personal", "subsonic:genre:Rock"}
	w, err := s.WaveWithSeeds(ctx, "", nil, seeds)
	if err != nil || len(w.Sequence) != 2 || w.Sequence[0].Track.ID != a.id("song") || w.Sequence[1].Track.ID != b.id("song") {
		t.Fatal(err, w)
	}
	// A queued track on one server does not suppress the same raw ID on another.
	v, err := s.WaveWithSeeds(ctx, w.Session, []string{w.Sequence[0].Track.FullID()}, seeds)
	if err != nil || len(v.Sequence) != 1 || v.Sequence[0].Track.ID != b.id("song") {
		t.Fatal(err, v)
	}
	before := a.calls.Load()
	entity := append(seeds, "track:"+string(b.id("song")))
	radio, err := s.WaveWithSeeds(ctx, "", nil, entity)
	if err != nil || len(radio.Sequence) != 1 || radio.Sequence[0].Track.ID != b.id("related") || a.calls.Load() != before {
		t.Fatal("cross-server entity", err, radio)
	}
	b.failed.Store(true)
	if _, err = s.WaveWithSeeds(ctx, radio.Session, nil, entity); err == nil || a.calls.Load() != before {
		t.Fatal("entity fell back to unrelated server")
	}
	if _, err = s.WaveWithSeeds(ctx, "", nil, []string{"artist:subsonic-removed-artist"}); !errors.Is(err, errID) || a.calls.Load() != before {
		t.Fatal("removed server", err)
	}
	if fallback, err := s.WaveWithSeeds(ctx, w.Session, nil, seeds); err != nil || len(fallback.Sequence) != 1 || fallback.Sequence[0].Track.ID != a.id("song") {
		t.Fatal("discarded working server", err)
	}
	a.failed.Store(true)
	if _, err = s.WaveWithSeeds(ctx, "", nil, seeds); err == nil {
		t.Fatal("all failures hidden")
	}
}

func TestGroupRoutesResultsPlaylistAndLikesByScopedID(t *testing.T) {
	ctx := t.Context()
	a, b := newGroupProbe(t), newGroupProbe(t)
	g, s := groupServices(a, b)
	p, err := s.SearchPage(ctx, "Test", "all", 0)
	if err != nil || len(p.Tracks) != 2 || len(p.Playlists) != 2 {
		t.Fatal(err, p)
	}
	for i, c := range []*groupProbe{a, b} {
		if p.Tracks[i].ID != c.id("song") || p.Playlists[i].Kind != c.id("pl") || p.Playlists[i].Owner.UID != c.Identity().UID {
			t.Fatal("unscoped search result")
		}
	}
	likes, err := s.Likes(ctx, g.Identity().UID)
	if err != nil || len(likes) != 2 || likes[0].ID == likes[1].ID || !likes[1].Starred {
		t.Fatal(err, likes)
	}
	before := a.calls.Load()
	list := p.Playlists[1]
	songs, err := s.Playlist(ctx, list.Owner.UID, list.Kind)
	if err != nil || len(songs) != 1 || songs[0].ID != b.id("song") {
		t.Fatal(err, songs)
	}
	if err = s.Like(ctx, g.Identity().UID, songs[0]); err != nil {
		t.Fatal(err)
	}
	if err = s.Unlike(ctx, g.Identity().UID, songs[0]); err != nil {
		t.Fatal(err)
	}
	stream, err := s.Stream(ctx, songs[0], music.Normal)
	if err != nil || !strings.HasPrefix(stream.URL, b.base+"/rest/stream.view?") {
		t.Fatal("wrong stream origin", err)
	}
	b.failed.Store(true)
	if err = s.Like(ctx, g.Identity().UID, songs[0]); err == nil {
		t.Fatal("missing like failure")
	}
	if _, err = s.Playlist(ctx, list.Owner.UID, list.Kind); err == nil {
		t.Fatal("missing playlist failure")
	}
	if err = s.Like(ctx, g.Identity().UID, music.Track{ID: "subsonic-removed-song"}); !errors.Is(err, errID) {
		t.Fatal("unknown song", err)
	}
	if a.calls.Load() != before {
		t.Fatal("server A received server B's operation")
	}
	results, err := s.SearchPage(ctx, "Test", "track", 0)
	if err != nil || results.Warning == "" || len(results.Tracks) != 1 || results.Tracks[0].ID != a.id("song") {
		t.Fatal("partial server search", results, err)
	}
	lists, err := g.Playlists(ctx, g.Identity().UID)
	if err != nil || len(lists) != 1 || lists[0].Kind != a.id("pl") {
		t.Fatal("partial server playlists", lists, err)
	}
	failedBefore := b.calls.Load()
	tracks, err := s.Tracks(ctx, []string{p.Tracks[1].FullID(), "subsonic-removed-song", p.Tracks[0].FullID(), p.Tracks[1].FullID()})
	if err != nil || len(tracks) != 1 || tracks[0].ID != a.id("song") || b.calls.Load() != failedBefore+1 {
		t.Fatal("mixed history lost healthy server or retried failed one", tracks, err)
	}
	a.failed.Store(true)
	if _, err = g.SearchPage(ctx, "Test", "track", 0); err == nil {
		t.Fatal("failed search presented as empty")
	}
}
