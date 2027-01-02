package subsonic

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"yago/internal/httpheaders"
	"yago/internal/music"
)

const password = "p@ss + %#"

func checkAuth(t *testing.T, q url.Values) {
	t.Helper()
	token := md5.Sum([]byte(password + q.Get("s")))
	if q.Get("u") != "user" || q.Get("c") != "YaGo" || q.Get("f") != "json" || q.Get("v") != "1.16.1" ||
		q.Has("apiKey") || q.Has("p") || len(q.Get("s")) < 6 || q.Get("t") != hex.EncodeToString(token[:]) {
		t.Error("invalid password authentication")
	}
}

func fixture(t *testing.T, answer func(string, url.Values) string) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/my/music/rest/") || !strings.HasSuffix(r.URL.Path, ".view") {
			t.Error("base path changed")
		}
		q := r.URL.Query()
		checkAuth(t, q)
		method := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/my/music/rest/"), ".view")
		fields := answer(method, q)
		if fields != "" {
			fields = "," + fields
		}
		fmt.Fprintf(w, `{"subsonic-response":{"status":"ok","version":"1.16.1"%s}}`, fields)
	}))
	t.Cleanup(s.Close)
	c, err := New(s.URL+"/my/music/rest/", "user", password)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const sample = `{"id":"s/1:2","title":"Test","artist":"Alpha","artists":[{"id":"b","name":"Beta"},{"id":1,"name":"Alpha"}],"album":"ABC","albumId":42,"duration":3.25,"starred":"2020-01-01T00:00:00Z","suffix":"flac","bitRate":984,"path":"/private","coverArt":"https://private.invalid/"}`

func TestLibraryAndStream(t *testing.T) {
	ctx := t.Context()
	var stars atomic.Int32
	c := fixture(t, func(method string, q url.Values) string {
		switch method {
		case "ping":
			return ""
		case "search3":
			if q.Get("songCount") != "41" || q.Get("artistCount") != "41" || q.Get("query") != "тест" {
				t.Error("invalid search parameters")
			}
			return `"searchResult3":{"song":[` + sample + `],"album":[{"id":"42","name":"ABC"}],"artist":[{"id":"b","name":"Beta"}]}`
		case "getPlaylists":
			return `"playlists":{"playlist":[{"id":"123","name":"Тест","songCount":1},{"id":"345","name":"Hidden"}]}`
		case "getPlaylist":
			if q.Get("id") != "123" {
				t.Error("playlist id")
			}
			return `"playlist":{"entry":[` + sample + `]}`
		case "getArtist":
			if q.Get("id") != "b" {
				t.Error("artist id")
			}
			return `"artist":{"album":[{"id":"42","songCount":1}]}`
		case "getAlbum":
			if q.Get("id") != "42" {
				t.Error("album id")
			}
			return `"album":{"song":[` + sample + `]}`
		case "getSong":
			if q.Get("id") != "s/1:2" {
				t.Error("song id")
			}
			return `"song":` + sample
		case "star", "unstar":
			if q.Get("id") != "s/1:2" {
				t.Error("star id")
			}
			if method == "star" {
				stars.Add(1)
			} else {
				stars.Add(-1)
			}
			return ""
		case "getStarred2":
			return `"starred2":{"song":[` + sample + `]}`
		}
		t.Errorf("unexpected method %s", method)
		return ""
	})
	account, err := c.Account(ctx)
	if err != nil || account != c.Identity() || !music.IsSubsonic(account.UID) {
		t.Fatal("profile", err)
	}
	p, err := c.SearchPage(ctx, "тест", "all", 0)
	if err != nil || len(p.Tracks) != 1 || len(p.Artists) != 1 || len(p.Albums) != 1 || len(p.Playlists) != 1 || p.More || p.Playlists[0].Owner.UID != account.UID {
		t.Fatal("search", err)
	}
	song := p.Tracks[0]
	if song.Artist() != "Beta, Alpha" || !song.Starred || song.DurationMS != 3250 || song.Albums[0] != p.Albums[0] || song.Artists[0] != p.Artists[0] || strings.Count(song.FullID(), ":") != 1 {
		t.Fatal(song)
	}
	b, _ := json.Marshal(song)
	if strings.Contains(string(b), "private") || strings.Contains(string(b), password) {
		t.Fatal("private data in song")
	}
	check := func(ts []music.Track, e error) {
		t.Helper()
		if e != nil || len(ts) != 1 || ts[0].ID != song.ID {
			t.Fatal("track lookup", e)
		}
	}
	check(c.Tracks(ctx, []string{song.FullID()}))
	check(c.Playlist(ctx, account.UID, p.Playlists[0].Kind))
	check(c.Likes(ctx, account.UID))
	ts, _, err := c.AlbumPage(ctx, p.Albums[0].ID, 0)
	check(ts, err)
	ts, _, err = c.ArtistTracks(ctx, p.Artists[0].ID, 0)
	check(ts, err)
	if c.Like(ctx, account.UID, song) != nil || stars.Load() != 1 || c.Unlike(ctx, account.UID, song) != nil || stars.Load() != 0 {
		t.Fatal("favorite")
	}
	var salt string
	for _, quality := range []music.Quality{music.Normal, music.High, music.Lossless} {
		info, err := c.Stream(ctx, song, quality)
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.NewRequest("GET", info.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if client, e := httpheaders.SubsonicStreamClient(r); e != nil || client == nil {
			t.Fatal("stream rejected")
		}
		q := r.URL.Query()
		checkAuth(t, q)
		if q.Get("id") != "s/1:2" || salt == q.Get("s") {
			t.Fatal("id or reused salt")
		}
		salt = q.Get("s")
		if quality == music.Lossless {
			if info.Codec != "flac" || q.Get("format") != "raw" || q.Has("maxBitRate") {
				t.Fatal("FLAC")
			}
		} else if info.Codec != "mp3" || q.Get("format") != "mp3" || q.Get("maxBitRate") != fmt.Sprint(quality) {
			t.Fatal("MP3")
		}
		file, err := c.Download(ctx, song, quality)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(file.URL)
		if err != nil || u.Path != "/my/music/rest/download.view" || u.Query().Has("maxBitRate") || u.Query().Get("id") != "s/1:2" {
			t.Fatal("offline request must use the download endpoint")
		}
		checkAuth(t, u.Query())
		if quality == music.Lossless {
			if file.Codec != "flac" || u.Query().Has("format") || u.Query().Has("bitrate") {
				t.Fatal("original FLAC download")
			}
		} else if file.Codec != "mp3" || u.Query().Get("format") != "mp3" || u.Query().Get("bitrate") != fmt.Sprint(quality) {
			t.Fatal("MP3 download")
		}
	}
}

func TestScopedCredentialsAndErrors(t *testing.T) {
	for _, bad := range []string{"https://a:b@server", "http://example.org", "http://192.168.0.1:0", "https://site?x=3", "https://site#x", "https://site/a/%2e%2e", "https://site/a/%255c"} {
		if ValidServerURL(bad) {
			t.Errorf("bad address accepted %q", bad)
		}
	}
	if _, err := New("http://localhost:4533", "", "secret"); err == nil {
		t.Fatal("API key in plaintext")
	}
	const key = "test_key"
	var redirected atomic.Bool
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/ping.view" {
			redirected.Store(true)
			return
		}
		q := r.URL.Query()
		if q.Get("apiKey") != key || q.Has("u") || q.Has("t") || q.Has("s") || q.Has("p") {
			t.Error("API key mode")
		}
		http.Redirect(w, r, "/other", 302)
	}))
	defer s.Close()
	c, err := New(s.URL, "", key)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = s.Client().Transport
	if _, err = c.Account(t.Context()); err == nil || redirected.Load() || strings.Contains(err.Error(), key) {
		t.Fatal("unsafe redirect")
	}
	other, _ := New(s.URL, "", "other")
	if _, err = c.Stream(t.Context(), music.Track{ID: other.id("20")}, music.High); !errors.Is(err, errID) {
		t.Fatal("cross-account request")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Account(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation")
	}
	s.Close()
	if _, err = c.Account(t.Context()); err == nil || strings.Contains(err.Error(), key) {
		t.Fatal("transport error not sanitized")
	}
}

func TestRejectInvalidResponses(t *testing.T) {
	for _, body := range []string{`{"subsonic-response":{"status":"failed","error":{"code":40,"message":"secret"}}}`, `{"status":"ok"}`, `<html>secret</html>`, "oversized"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if body == "oversized" {
				w.Header().Set("Content-Length", fmt.Sprint(responseLimit+1))
			}
			fmt.Fprint(w, body)
		}))
		c, _ := New(s.URL, "me", password)
		_, err := c.Account(t.Context())
		s.Close()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("expected safe error")
		}
	}
}

func TestLibraryPagination(t *testing.T) {
	index := `{"id":"1","name":"Alpha"}`
	c := fixture(t, func(method string, p url.Values) string {
		switch method {
		case "getArtists":
			return `"artists":{"index":[{"artist":[` + strings.Repeat(index+",", music.PageSize-1) + index + `]},{"artist":[{"id":"2","name":"Beta"}]}]}`
		case "getAlbumList2":
			if p.Get("offset") != "40" || p.Get("size") != "41" || p.Get("type") != "alphabeticalByName" {
				t.Error("album window")
			}
			return `"albumList2":{"album":[` + index + `]}`
		case "getStarred2":
			return `"starred2":{"song":[` + strings.Repeat(sample+",", music.PageSize) + `{"id":"tail","title":"Last"}]}`
		case "search3":
			if p.Get("songOffset") != "40" || p.Get("artistCount") != "0" || p.Get("albumCount") != "0" {
				t.Error("search window")
			}
			return `"searchResult3":{"song":[` + strings.Repeat(sample+",", music.PageSize) + sample + `]}`
		}
		t.Error(method)
		return ""
	})
	p, err := c.LibraryPage(t.Context(), "artist", 0)
	if err != nil || len(p.Artists) != music.PageSize || !p.More {
		t.Fatal("artist page one", err)
	}
	p, err = c.LibraryPage(t.Context(), "artist", 1)
	if err != nil || len(p.Artists) != 1 || p.Artists[0].Name != "Beta" || p.More {
		t.Fatal("artist page two", err)
	}
	p, err = c.LibraryPage(t.Context(), "album", 1)
	if err != nil || len(p.Albums) != 1 || p.More {
		t.Fatal("album page", err)
	}
	p, err = c.SearchPage(t.Context(), "test", "track", 1)
	if err != nil || len(p.Tracks) != music.PageSize || !p.More {
		t.Fatal("track page", err)
	}
	tracks, more, err := c.LikesPage(t.Context(), c.Identity().UID, 0)
	if err != nil || len(tracks) != music.PageSize || !more {
		t.Fatal("first favourites", err)
	}
	tracks, more, err = c.LikesPage(t.Context(), c.Identity().UID, 1)
	if err != nil || len(tracks) != 1 || !tracks[0].Starred || tracks[0].Title != "Last" || more {
		t.Fatal("last favourite", err)
	}
}
