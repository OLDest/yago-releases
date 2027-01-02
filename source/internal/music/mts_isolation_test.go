package music

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type mtsWaveTransport struct{ queue []string }

func (p *mtsWaveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	var body struct{ Queue []string }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	p.queue = body.Queue
	const data = `{"radioSessionId":"s","sequence":[{"track":{"id":"1"}}]}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestMTSWaveIsolation(t *testing.T) {
	ctx := t.Context()
	input := []string{"1", "mts-2", "3:mts-4", "5", "mts-6:mts-7"}
	original := slices.Clone(input)
	transport := &mtsWaveTransport{}
	yandex := &API{Base: Base, HTTP: &http.Client{Transport: transport}}
	if _, err := yandex.Wave(ctx, "", input); err != nil || !slices.Equal(transport.queue, []string{"1", "5"}) {
		t.Fatalf("Yandex queue %v, %v", transport.queue, err)
	}
	if !slices.Equal(input, original) {
		t.Fatal("filter changed playback queue")
	}
	y, z := &waveProbe{}, &waveProbe{prefix: "zvuk-"}
	mixed := &Services{Yandex: &API{Backend: y}, Zvuk: &API{Backend: z}}
	w, err := mixed.WaveWithSeeds(ctx, "", append(input, "zvuk-8"), nil)
	if err != nil || !slices.Equal(y.queue, []string{"1", "5"}) || !slices.Equal(z.queue, []string{"zvuk-8"}) {
		t.Fatalf("mixed queues %v, %v, %v", y.queue, z.queue, err)
	}
	if err := mixed.Feedback(ctx, w.Session, w.Batch, "skip", Track{ID: "mts-2"}, 1); err != nil || y.feedbackID != "" || z.feedbackID != "" {
		t.Fatal("mixed feedback escaped MTS")
	}
	for _, seed := range []string{"track:mts-2", "artist:mts-3", "album:mts-4", "zvuk:radio:TRACK:mts-5"} {
		if _, err := mixed.WaveWithSeeds(ctx, "", nil, []string{seed}); !errors.Is(err, errForeignObject) {
			t.Fatalf("accepted foreign seed %q", seed)
		}
	}
	if y.calls != 1 || z.calls != 1 {
		t.Fatal("sent a foreign seed")
	}
}

func TestMTSIsolationBeforeProviderDispatch(t *testing.T) {
	if !IsMTS("mts-42") || IsMTS("42") || Source("mts-42") != "МТС Музыка" {
		t.Fatal("incorrect MTS source")
	}
	// Any request reaching HTTP or an embedded backend would panic here.
	for _, api := range []*API{{}, {Backend: struct{ Backend }{}}} {
		checkMTSIsolation(t, api)
	}
}

func checkMTSIsolation(t *testing.T, api *API) {
	t.Helper()
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, errForeignObject) {
			t.Fatalf("expected rejection, got %v", err)
		}
	}
	const id = "mts-42"
	_, err := api.Tracks(ctx, []string{"1", "2:mts-3"})
	check(err)
	_, err = api.Playlists(ctx, id)
	check(err)
	_, err = api.Playlist(ctx, id, "1")
	check(err)
	_, err = api.Playlist(ctx, "1", id)
	check(err)
	_, err = api.Likes(ctx, id)
	check(err)
	_, _, err = api.LikesPage(ctx, id, 0)
	check(err)
	_, _, err = api.HistoryTracks(ctx, []HistoryRef{{ID: "1", AlbumID: id}}, 0)
	check(err)
	_, _, err = api.AlbumPage(ctx, id, 0)
	check(err)
	_, _, err = api.ArtistTracks(ctx, id, 0)
	check(err)
	check(api.Dislike(ctx, "1", "artist", id, false))
	check(api.Like(ctx, id, Track{ID: "1"}))
	_, err = api.WaveWithSeeds(ctx, "", nil, []string{"track:mts-42"})
	check(err)
	for _, track := range []Track{{ID: id}, {ID: "1", Albums: []Album{{ID: id}}}, {ID: "1", Artists: []Named{{ID: id}}}} {
		check(api.Like(ctx, "1", track))
		check(api.Unlike(ctx, "1", track))
		_, err = api.Stream(ctx, track, High)
		check(err)
		if err := api.Feedback(ctx, "sess", "batch", "skip", track, 0); err != nil {
			t.Fatal(err)
		}
	}
}
