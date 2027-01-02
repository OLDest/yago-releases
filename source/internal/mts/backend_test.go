package mts

import (
	"net/http"
	"strings"
	"testing"
	"yago/internal/music"
)

func TestSharedMTSRouting(t *testing.T) {
	c := New("test-only")
	c.verified.Store(true)
	var actions []string
	c.api.HTTP.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "mts-") || r.URL.Host != "api.music.yandex.net" {
			t.Error("wrong route")
		}
		actions = append(actions, r.URL.Path)
		if strings.Contains(r.URL.Path, "rotor") {
			return reply(200, `{"radioSessionId":"session","sequence":[{"track":{"id":"3","title":"M"}}]}`), nil
		}
		return reply(200, `{"result":{}}`), nil
	})
	ctx := t.Context()
	s := &music.Services{MTS: &music.API{Backend: c}, MTSAccount: music.Account{UID: "mts-9"}}
	a := &music.API{Backend: s}
	track := music.Track{ID: "mts-3", Albums: []music.Album{{ID: "mts-2"}}}
	if err := a.Like(ctx, "all-x", track); err != nil {
		t.Fatal(err)
	}
	if err := a.Unlike(ctx, "all-x", track); err != nil {
		t.Fatal(err)
	}
	if err := a.Dislike(ctx, "all-x", "track", track.ID, false); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 3 {
		t.Fatal(actions)
	}
	for _, p := range actions {
		if !strings.Contains(p, "/users/9/") {
			t.Fatal(p)
		}
	}
	if a.Like(ctx, "all-x", music.Track{ID: "42"}) == nil || a.Like(ctx, "all-x", music.Track{ID: "mts-3", Albums: []music.Album{{ID: "2"}}}) == nil || len(actions) != 3 {
		t.Fatal("cross-account operation")
	}
	w, err := a.WaveWithSeeds(ctx, "", []string{"123", "mts-7"}, []string{"track:mts-3"})
	if err != nil || len(w.Sequence) != 1 || w.Sequence[0].Track.ID != "mts-3" {
		t.Fatal("wave", err)
	}
	if err = a.Feedback(ctx, w.Session, w.Batch, "skip", track, 2); err != nil || len(actions) != 5 {
		t.Fatal("feedback", err, actions)
	}
	c.Close()
	if a.Like(ctx, "all-x", track) == nil || len(actions) != 5 {
		t.Fatal("closed connection")
	}
}
