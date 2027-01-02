package mts

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"yago/internal/music"
)

func verifiedClient(t *testing.T, handle fakeTransport) *Client {
	t.Helper()
	c := New("synthetic")
	t.Cleanup(c.Close)
	c.api.HTTP.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "synthetic") {
			t.Fatal("insecure request")
		}
		if r.URL.Host == "api.music.yandex.net" {
			if r.Header.Get("Authorization") != "OAuth synthetic" {
				t.Fatal("missing account token")
			}
			if r.URL.Path == "/account/status" {
				return reply(200, `{"result":{"account":{"uid":11}}}`), nil
			}
		} else if r.Header.Get("Authorization") != "" {
			t.Fatal("credential sent to CDN")
		}
		return handle(r)
	})
	if _, err := c.Account(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStreamKeepsScopedTrackAndIsolatesAuthentication(t *testing.T) {
	c := verifiedClient(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://api.music.yandex.net/tracks/44/download-info":
			return reply(200, `{"result":[{"codec":"mp3","bitrateInKbps":192,"downloadInfoUrl":"https://storage.music.yandex.net/metadata"}]}`), nil
		case "https://storage.music.yandex.net/metadata":
			return reply(200, "<info><host>cdn.yandex.net</host><path>/fake.mp3</path><ts>10</ts><s>salt</s></info>"), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	track := music.Track{ID: "mts-44", Artists: []music.Named{{ID: "mts-22"}}, Albums: []music.Album{{ID: "mts-33"}}}
	info, err := c.Stream(t.Context(), track, music.Normal)
	if err != nil || !strings.HasPrefix(info.URL, "https://cdn.yandex.net/") || info.Bitrate != 192 {
		t.Fatal("missing MP3", err)
	}
	if track.ID != "mts-44" || track.Artists[0].ID != "mts-22" || track.Albums[0].ID != "mts-33" {
		t.Fatal("changed queue metadata")
	}
}

func TestStreamRequiresActiveAccountAndAvailableMTSTrack(t *testing.T) {
	c := New("synthetic")
	reject := func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected network request")
		return nil, nil
	}
	c.api.HTTP.Transport = fakeTransport(reject)
	track := music.Track{ID: "mts-44"}
	if _, err := c.Stream(t.Context(), track, music.High); !errors.Is(err, errToken) {
		t.Fatal("unverified token accepted", err)
	}
	c = verifiedClient(t, reject)
	unavailable := false
	for _, item := range []music.Track{
		{ID: "44"}, {ID: "zvuk-44"}, {ID: "musify-44"}, {ID: "mts-44:1"}, {ID: "mts-../44"},
		{ID: "mts-44", LocalURI: "file:///bad"}, {ID: "mts-44", Available: &unavailable},
		{ID: "mts-44", Albums: []music.Album{{ID: "zvuk-1"}}}, {ID: "mts-44", Artists: []music.Named{{ID: "1"}}},
	} {
		if _, err := c.Stream(t.Context(), item, music.High); err == nil {
			t.Fatal("invalid track accepted")
		}
	}
	c.Close()
	if _, err := c.Stream(t.Context(), track, music.High); !errors.Is(err, errToken) {
		t.Fatal("closed client accepted", err)
	}
}

func TestStreamDenialStopsRetries(t *testing.T) {
	for _, status := range []int{302, 401, 403} {
		count := 0
		c := verifiedClient(t, func(r *http.Request) (*http.Response, error) {
			count++
			resp := reply(status, "synthetic")
			resp.Header.Set("Location", "https://other.example/synthetic")
			return resp, nil
		})
		info, err := c.Stream(t.Context(), music.Track{ID: "mts-44"}, music.High)
		if err == nil || info.URL != "" || count != 1 || strings.Contains(err.Error(), "synthetic") {
			t.Fatalf("unsafe response to %d", status)
		}
	}
}

func TestStreamQualityAndURLChecks(t *testing.T) {
	result := `{"result":[{"codec":"mp3","bitrateInKbps":320,"downloadInfoUrl":"https://cdn.yandex.net/meta"}]}`
	c := verifiedClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/tracks/44/download-info" &&
			(r.URL.Path != "/get-file-info" || r.URL.Query().Get("trackId") != "44" || r.URL.Query().Get("quality") != "lossless") {
			t.Fatal("unexpected request")
		}
		return reply(200, result), nil
	})
	track := music.Track{ID: "mts-44"}
	info, err := c.Stream(t.Context(), track, music.Normal)
	if !errors.Is(err, music.ErrQualityUnavailable) || len(info.Available) != 1 || info.Available[0] != music.High || info.URL != "" {
		t.Fatal("incorrect quality fallback", err)
	}
	for _, path := range []string{"https://cdn.yandex.net/audio", "http://cdn.yandex.net/audio", "https://cdn.yandex.net.evil.example/", "https://user@cdn.yandex.net/", "https://cdn.yandex.net:8080/", "https://cdn.yandex.net/?token=synthetic"} {
		result = `{"result":{"downloadInfo":{"codec":"flac","url":"` + path + `"}}}`
		info, err = c.Stream(t.Context(), track, music.Lossless)
		if path == "https://cdn.yandex.net/audio" {
			if err != nil || info.URL != path || info.Codec != "flac" {
				t.Fatal("missing native FLAC", err)
			}
		} else if err == nil || info.URL != "" {
			t.Fatal("insecure stream accepted")
		}
	}
}
