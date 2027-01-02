package mts

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"yago/internal/music"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestCatalogue(t *testing.T) {
	const track = `{"id":"44","title":"Test","artists":[{"id":22,"name":"A"}],"albums":[{"id":"33"}],"durationMs":1000,"localUri":"file:///bad","coverUri":"bad"}`
	c := New("synthetic")
	defer c.Close()
	c.api.HTTP.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.music.yandex.net" || r.Header.Get("Authorization") != "OAuth synthetic" || strings.Contains(r.URL.String(), "synthetic") {
			t.Fatal("wrong host or authentication")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /account/status":
			return reply(200, `{"result":{"account":{"uid":11,"displayName":"A"}}}`), nil
		case "GET /search":
			q := r.URL.Query()
			if q.Get("type") != "track" || q.Get("text") != "A & B" || q.Get("page") != "1" {
				t.Fatal("invalid search parameters")
			}
			return reply(200, `{"result":{"tracks":{"results":[`+track+`,{"id":"../bad","title":"bad"}],"perPage":40,"total":100}}}`), nil
		case "GET /users/11/likes/tracks":
			return reply(200, `{"result":{"library":{"tracks":[{"id":44,"albumId":33}]}}}`), nil
		case "POST /tracks":
			if r.FormValue("track-ids") != "44:33" {
				t.Fatal("invalid metadata lookup")
			}
			return reply(200, `{"result":[`+track+`]}`), nil
		case "GET /users/11/playlists/list":
			return reply(200, `{"result":[{"kind":55,"title":"Test","trackCount":1},{"kind":"../bad"}]}`), nil
		case "GET /users/11/playlists/55":
			return reply(200, `{"result":{"tracks":[{"track":`+track+`}]}}`), nil
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
			return nil, nil
		}
	})
	ctx := t.Context()
	a, err := c.Account(ctx)
	if err != nil || a.UID != "mts-11" || a.DisplayName != "A" {
		t.Fatal(a, err)
	}
	p, err := c.SearchPage(ctx, "A & B", "track", 1)
	if err != nil || !p.More || len(p.Tracks) != 1 {
		t.Fatal(p, err)
	}
	got := p.Tracks[0]
	if !ValidID(got.ID) || got.ID != "mts-44" || got.LocalURI != "" || got.CoverURI != "" || got.Artists[0].ID != "mts-22" || got.Albums[0].ID != "mts-33" {
		t.Fatal(got)
	}
	likes, more, err := c.LikesPage(ctx, a.UID, 0)
	if err != nil || more || len(likes) != 1 || !likes[0].Starred || likes[0].ID != got.ID {
		t.Fatal(likes, more, err)
	}
	lists, err := c.Playlists(ctx, a.UID)
	if err != nil || len(lists) != 1 || lists[0].Owner.UID != a.UID || lists[0].Kind != "mts-55" || !lists[0].ReadOnly {
		t.Fatal(lists, err)
	}
	songs, err := c.Playlist(ctx, lists[0].Owner.UID, lists[0].Kind)
	if err != nil || len(songs) != 1 || songs[0].ID != got.ID {
		t.Fatal(songs, err)
	}
}

func TestRefuseForeignObjectsAndBadToken(t *testing.T) {
	ctx := t.Context()
	for _, value := range []string{"", "bad\r\nInjected: header", "bad token", strings.Repeat("x", 8193)} {
		if _, err := New(value).Account(ctx); !errors.Is(err, errToken) {
			t.Fatal("invalid token accepted")
		}
	}
	c := New("synthetic")
	c.api.HTTP.Transport = fakeTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected API call")
		return nil, nil
	})
	for _, id := range []music.ID{"", "43", "zvuk-5", "mts-", "mts-0", "mts-../22", "mts-12?x=y", "mts-12:13"} {
		if ValidID(id) {
			t.Fatal("invalid ID", id)
		}
		if _, err := c.Playlist(ctx, "mts-11", id); !errors.Is(err, errID) {
			t.Fatal(id, err)
		}
	}
}

func TestNoRedirectOrCredentialDisclosure(t *testing.T) {
	c := New("synthetic")
	for _, status := range []int{302, 401, 403, 500, 200} {
		requests := 0
		c.api.HTTP.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
			requests++
			resp := reply(status, "synthetic")
			resp.Header.Set("Location", "https://other.example/synthetic")
			return resp, nil
		})
		_, err := c.Account(t.Context())
		if requests != 1 || err == nil || strings.Contains(err.Error(), "synthetic") {
			t.Fatalf("unexpected handling of HTTP %d", status)
		}
	}
}
