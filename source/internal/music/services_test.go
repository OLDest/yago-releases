package music

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type routeProbe struct {
	Backend
	calls  int
	uid    ID
	id     ID
	fail   bool
	tracks []Track
	refs   []HistoryRef
	lists  []Playlist
}

func (p *routeProbe) Likes(context.Context, ID) ([]Track, error) {
	if p.fail {
		return nil, errors.New("unavailable")
	}
	return p.tracks, nil
}
func (p *routeProbe) LikesPage(_ context.Context, _ ID, page int) ([]Track, bool, error) {
	if p.fail {
		return nil, false, errors.New("unavailable")
	}
	start := min(page*PageSize, len(p.tracks))
	end := min(start+PageSize, len(p.tracks))
	return p.tracks[start:end], end < len(p.tracks), nil
}
func (p *routeProbe) History(context.Context) ([]HistoryRef, error) {
	if p.fail {
		return nil, errors.New("unavailable")
	}
	return p.refs, nil
}
func (p *routeProbe) Playlists(context.Context, ID) ([]Playlist, error) {
	if p.fail {
		return nil, errors.New("unavailable")
	}
	return p.lists, nil
}

func (p *routeProbe) Like(_ context.Context, uid ID, t Track) error {
	p.calls++
	p.uid = uid
	p.id = t.ID
	return nil
}
func (p *routeProbe) Unlike(ctx context.Context, uid ID, t Track) error {
	return p.Like(ctx, uid, t)
}
func (p *routeProbe) AlbumPage(_ context.Context, id ID, _ int) ([]Track, bool, error) {
	p.calls++
	p.id = id
	return p.tracks, false, nil
}
func (p *routeProbe) ArtistTracks(ctx context.Context, id ID, page int) ([]Track, bool, error) {
	return p.AlbumPage(ctx, id, page)
}
func (p *routeProbe) Playlist(_ context.Context, uid, id ID) ([]Track, error) {
	p.calls++
	p.uid, p.id = uid, id
	return p.tracks, nil
}
func (p *routeProbe) Stream(_ context.Context, t Track, _ Quality) (StreamInfo, error) {
	p.calls++
	p.id = t.ID
	return StreamInfo{URL: string(t.ID)}, nil
}
func (p *routeProbe) Tracks(_ context.Context, ids []string) ([]Track, error) {
	p.calls++
	if p.fail {
		return nil, errors.New("unavailable")
	}
	ts := []Track{}
	for _, id := range ids {
		ts = append(ts, Track{ID: ID(id)})
	}
	return ts, nil
}
func (p *routeProbe) SearchPage(context.Context, string, string, int) (SearchPage, error) {
	if p.fail {
		return SearchPage{}, errors.New("provider unavailable")
	}
	return SearchPage{Tracks: p.tracks}, nil
}
func TestServicesRouteCredentialsAndKeepIdenticalIDsSeparate(t *testing.T) {
	ctx := context.Background()
	y, z := &routeProbe{}, &routeProbe{}
	s := &Services{Yandex: &API{Backend: y}, Zvuk: &API{Backend: z}, YandexAccount: Account{UID: "y-user"}, ZvukAccount: Account{UID: "zvuk-user"}}
	for _, id := range []ID{"123", "zvuk-123"} {
		if e := s.Like(ctx, "combined-user", Track{ID: id}); e != nil {
			t.Fatal(e)
		}
	}
	if y.calls != 1 || z.calls != 1 || y.uid != "y-user" || z.uid != "zvuk-user" {
		t.Fatal("credential routing", y, z)
	}
	ts, e := s.Tracks(ctx, []string{"zvuk-123", "123", "zvuk-123"})
	if e != nil || len(ts) != 3 || ts[0].ID != "zvuk-123" || ts[1].ID != "123" {
		t.Fatal(ts, e)
	}
	s.Zvuk = nil
	if _, e = s.Stream(ctx, Track{ID: "zvuk-123"}, High); e == nil || y.calls != 2 {
		t.Fatal("missing provider fell back", y.calls, e)
	}
}
func TestAllSearchRetainsWorkingServiceAndWarns(t *testing.T) {
	y, z := &routeProbe{tracks: []Track{{ID: "123"}}}, &routeProbe{fail: true}
	s := &Services{Yandex: &API{Backend: y}, Zvuk: &API{Backend: z}}
	r, e := s.SearchPage(context.Background(), "q", "all", 0)
	if e != nil || len(r.Tracks) != 1 || r.Warning == "" {
		t.Fatal(r, e)
	}
	y.fail = true
	if _, e = s.SearchPage(context.Background(), "q", "all", 0); e == nil {
		t.Fatal("all errors hidden")
	}
}
func TestCombinedLibraryShowsBothSourcesOnFirstPage(t *testing.T) {
	y, z := &routeProbe{}, &routeProbe{}
	for i := 0; i < 80; i++ {
		id := ID(fmt.Sprint(i))
		y.tracks = append(y.tracks, Track{ID: id})
		y.refs = append(y.refs, HistoryRef{ID: id, Date: "2026-11-17"})
	}
	z.tracks = []Track{{ID: "zvuk-1"}, {ID: "zvuk-2"}}
	z.refs = []HistoryRef{{ID: "zvuk-1", Date: "2026-11-17T12:00:00Z"}}
	y.lists = []Playlist{{Kind: "1"}, {Kind: "2"}}
	z.lists = []Playlist{{Kind: "zvuk-1"}}
	s := &Services{Yandex: &API{Backend: y}, Zvuk: &API{Backend: z}}
	ts, more, e := s.LikesPage(context.Background(), "all", 0)
	if e != nil || !more || ts[1].ID != "zvuk-1" || len(ts) != 42 {
		t.Fatal("favorites merge", e)
	}
	refs, e := s.History(context.Background())
	if e != nil || refs[1].ID != "zvuk-1" {
		t.Fatal("history merge", e)
	}
	lists, e := s.Playlists(context.Background(), "all")
	if e != nil || lists[1].Kind != "zvuk-1" {
		t.Fatal("playlist merge", e)
	}
	z.fail = true
	ts, _, e = s.LikesPage(context.Background(), "all", 0)
	if !IsPartialLibrary(e) || len(ts) != 40 {
		t.Fatal("partial favorites discarded", e)
	}
	lists, e = s.Playlists(context.Background(), "all")
	if !IsPartialLibrary(e) || len(lists) != 2 {
		t.Fatal("partial playlists discarded", e)
	}
}

func TestSubsonicMixedLibrary(t *testing.T) {
	ctx := t.Context()
	y := &routeProbe{tracks: []Track{{ID: "1"}, {ID: "2"}}}
	z := &routeProbe{tracks: []Track{{ID: "zvuk-1"}}}
	sub := &routeProbe{tracks: []Track{{ID: "subsonic-1", Starred: true}}, lists: []Playlist{{Kind: "subsonic-p"}}}
	s := &Services{Yandex: &API{Backend: y}, Zvuk: &API{Backend: z}, YandexAccount: Account{UID: "y"}, ZvukAccount: Account{UID: "zvuk-u"}}
	legacy, err := s.Account(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.Subsonic = &API{Backend: sub}
	s.SubsonicAccount.UID = "subsonic-u"
	a, err := s.Account(ctx)
	if err != nil || a.UID == legacy.UID || Source(sub.tracks[0].ID) != "Subsonic" {
		t.Fatal(a, err)
	}
	for _, fn := range []func() ([]Track, error){
		func() ([]Track, error) { return s.Search(ctx, "hit") },
		func() ([]Track, error) { return s.Likes(ctx, a.UID) },
		func() ([]Track, error) { ts, _, e := s.LikesPage(ctx, a.UID, 0); return ts, e },
	} {
		ts, e := fn()
		if e != nil || len(ts) != 4 || ts[2].ID != "subsonic-1" || !ts[2].Starred {
			t.Fatal(ts, e)
		}
	}
	lists, err := s.Playlists(ctx, a.UID)
	if err != nil || len(lists) != 1 || lists[0].Kind != "subsonic-p" {
		t.Fatal(lists, err)
	}
	_, err = s.Playlist(ctx, a.UID, lists[0].Kind)
	if err != nil || sub.uid != "subsonic-u" || sub.id != "subsonic-p" {
		t.Fatal(sub, err)
	}
	for _, fn := range []func(context.Context, ID, Track) error{s.Like, s.Unlike} {
		if e := fn(ctx, a.UID, sub.tracks[0]); e != nil || sub.uid != "subsonic-u" || sub.id != "subsonic-1" {
			t.Fatal(sub, e)
		}
	}
	for _, fn := range []func(context.Context, ID, int) ([]Track, bool, error){s.AlbumPage, s.ArtistTracks} {
		if _, _, e := fn(ctx, "subsonic-browse", 0); e != nil || sub.id != "subsonic-browse" {
			t.Fatal(sub, e)
		}
	}
	info, err := s.Stream(ctx, sub.tracks[0], High)
	if err != nil || info.URL != "subsonic-1" || y.calls != 0 || z.calls != 0 {
		t.Fatal(info, err)
	}
	ts, e := s.Tracks(ctx, []string{"1", "subsonic-1", "zvuk-1", "subsonic-1"})
	if e != nil || len(ts) != 4 || ts[1].ID != "subsonic-1" || ts[3].ID != "subsonic-1" || y.calls != 1 || z.calls != 1 {
		t.Fatal(ts, e)
	}
	sub.fail = true
	ts, _, e = s.LikesPage(ctx, a.UID, 0)
	if !IsPartialLibrary(e) || len(ts) != 3 {
		t.Fatal(ts, e)
	}
	ts, _, e = s.HistoryTracks(ctx, []HistoryRef{{ID: "1"}, {ID: "subsonic-1"}}, 0)
	if !IsPartialLibrary(e) || len(ts) != 1 || ts[0].ID != "1" {
		t.Fatal(ts, e)
	}
	s.Subsonic = nil
	if restored, e := s.Account(ctx); e != nil || restored.UID != legacy.UID {
		t.Fatal(restored, e)
	}
	if _, e := s.Stream(ctx, sub.tracks[0], High); e == nil || y.calls != 2 || z.calls != 1 {
		t.Fatal("missing server fell back to another account")
	}
}

func TestSubsonicOnlyAndWaveIsolation(t *testing.T) {
	ctx := t.Context()
	server := &waveProbe{prefix: "subsonic-"}
	s := &Services{Subsonic: &API{Backend: server}, SubsonicAccount: Account{UID: "subsonic-a"}}
	a, e := s.Account(ctx)
	if e != nil || a.UID == "" {
		t.Fatal(a, e)
	}
	s.SubsonicAccount.UID = "subsonic-b"
	if b, e := s.Account(ctx); e != nil || b.UID == a.UID {
		t.Fatal(b, e)
	}
	y, z := &waveProbe{}, &waveProbe{prefix: "zvuk-"}
	s.Yandex, s.Zvuk = &API{Backend: y}, &API{Backend: z}
	w, e := s.WaveWithSeeds(ctx, "", []string{"subsonic-x:subsonic-a", "1"}, []string{"artist:subsonic-2"})
	if e != nil || y.calls != 0 || z.calls != 0 || server.calls != 1 || len(server.queue) != 1 || server.queue[0] != "subsonic-x:subsonic-a" || len(server.seeds) != 1 || server.seeds[0] != "artist:subsonic-2" {
		t.Fatal(y, z, server, e)
	}
	if e = s.Feedback(ctx, w.Session, w.Batch, "skip", Track{ID: "subsonic-x"}, 2); e != nil || y.feedbackID != "" || z.feedbackID != "" {
		t.Fatal(y, z, e)
	}
	// A restored queue can also be played with Yandex selected directly.
	direct := &API{}
	if _, e = direct.Stream(ctx, Track{ID: "subsonic-x"}, High); !errors.Is(e, errForeignObject) {
		t.Fatal(e)
	}
	if _, e = direct.Tracks(ctx, []string{"subsonic-x:subsonic-a"}); !errors.Is(e, errForeignObject) {
		t.Fatal(e)
	}
	if _, e = direct.Playlist(ctx, "subsonic-u", "1"); !errors.Is(e, errForeignObject) {
		t.Fatal(e)
	}
}
