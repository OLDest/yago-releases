package subsonic

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"yago/internal/music"
)

func TestWaveOptionsAndFilter(t *testing.T) {
	c := fixture(t, func(method string, q url.Values) string {
		switch method {
		case "getGenres":
			return `"genres":{"genre":[{"value":"Drum & Bass"},{"value":"Drum & Bass"},{"value":"Pop"},{"value":"|"},{"value":""}]}`
		case "getRandomSongs":
			if q.Get("fromYear") != "1980" || q.Get("toYear") != "1989" || q.Get("genre") != "Drum & Bass" || q.Get("size") == "" {
				t.Error("random song filters lost")
			}
			return `"randomSongs":{"song":[{"id":"old"},{"id":"new"},{"id":"new"},{"id":"video","isVideo":true},{"id":"another"}]}`
		}
		t.Errorf("unexpected method %s", method)
		return ""
	})
	opts, err := c.WaveOptions(t.Context())
	if err != nil || len(opts) < 4 || opts[0].Group != "serverGenre" || opts[0].Seed != "" || opts[1].Seed != "subsonic:genre:Drum & Bass" || opts[3].Group != "years" {
		t.Fatal("unexpected settings", opts, err)
	}
	seeds := []string{opts[1].Seed, "subsonic:years:1980-1989"}
	w, err := c.WaveWithSeeds(t.Context(), "", []string{string(c.id("old")) + ":album"}, seeds)
	if err != nil || !strings.HasPrefix(w.Session, "subsonic-wave:") || len(w.Sequence) != 2 || w.Sequence[0].Track.ID != c.id("new") || w.Sequence[1].Track.ID != c.id("another") {
		t.Fatal(err, w)
	}
	if _, err = c.WaveWithSeeds(t.Context(), w.Session, []string{string(c.id("old")), string(c.id("new")), string(c.id("another"))}, seeds); err == nil {
		t.Fatal("duplicates passed")
	}
}

func TestWaveTriesOtherRequestedGenreWhenExhausted(t *testing.T) {
	first := ""
	c := fixture(t, func(method string, q url.Values) string {
		genre := q.Get("genre")
		if method != "getRandomSongs" || genre != "Pop" && genre != "Rock" || q.Get("fromYear") != "1990" || q.Get("toYear") != "1999" {
			t.Error("wave lost filters")
		}
		if first == "" {
			first = genre
			return `"randomSongs":{"song":[{"id":"old"}]}`
		}
		if genre == first {
			t.Error("same genre requested twice")
		}
		return `"randomSongs":{"song":[{"id":"new"}]}`
	})
	w, err := c.WaveWithSeeds(t.Context(), "", []string{string(c.id("old"))}, []string{"subsonic:genre:Pop", "subsonic:genre:Rock", "subsonic:years:1990-1999"})
	if err != nil || len(w.Sequence) != 1 || w.Sequence[0].Track.ID != c.id("new") {
		t.Fatal(err, w)
	}
}

func TestSimilarSongsRadio(t *testing.T) {
	c := fixture(t, func(method string, q url.Values) string {
		switch method {
		case "getAlbum":
			if q.Get("id") != "album" {
				t.Error("wrong album")
			}
			return `"album":{"song":[{"id":"song"}]}`
		case "getSimilarSongs2":
			if q.Get("id") == "missing" {
				return `"similarSongs2":{}`
			}
			if (q.Get("id") != "song" && q.Get("id") != "artist") || q.Has("genre") || q.Get("count") == "" {
				t.Error("bad similarity request")
			}
			return `"similarSongs2":{"song":[{"id":"song"},{"id":"related"}]}`
		}
		t.Error("unexpected fallback", method)
		return ""
	})
	for _, tc := range []struct{ kind, id string }{{"track", "song"}, {"album", "album"}, {"artist", "artist"}} {
		w, err := c.WaveWithSeeds(t.Context(), "", nil, []string{tc.kind + ":" + string(c.id(music.ID(tc.id)))})
		if err != nil || w.Batch != "similar" || len(w.Sequence) == 0 || w.Sequence[len(w.Sequence)-1].Track.ID != c.id("related") {
			t.Fatal(tc.kind, err, w)
		}
		if tc.kind != "artist" && len(w.Sequence) != 1 {
			t.Fatal("seed repeated")
		}
	}
	if _, err := c.WaveWithSeeds(t.Context(), "", nil, []string{"artist:" + string(c.id("missing"))}); err == nil {
		t.Fatal("missing similar songs")
	}
	if _, err := c.WaveWithSeeds(t.Context(), "", nil, []string{"artist:subsonic-other-123"}); !errors.Is(err, errID) {
		t.Fatal(err)
	}
	if _, err := c.WaveWithSeeds(t.Context(), "", nil, []string{"subsonic:years:2021-1990"}); !errors.Is(err, errFilter) {
		t.Fatal(err)
	}
}
