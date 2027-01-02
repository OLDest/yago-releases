package subsonic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"yago/internal/music"
)

type song struct {
	ID, ArtistID, AlbumID music.ID
	Title, Artist, Album  string
	Artists               []music.Named
	Duration              float64
	Suffix, Starred       string
	BitRate               int
	UserRating            int
	IsDir, IsVideo        bool
}

type item struct {
	ID        music.ID
	Name      string
	SongCount int
}

// Subsonic returns full playlists, favourites and albums. Retain only the
// requested window, even if a server ignores the search limit.
type songWindow struct {
	offset, limit, skipped int
	items                  []song
	more                   bool
}

func (s *songWindow) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return nil
	}
	if token != json.Delim('[') {
		return errResponse
	}
	var skip json.RawMessage
	for n := 0; d.More(); n++ {
		if n < s.offset {
			if err := d.Decode(&skip); err != nil {
				return err
			}
			s.skipped++
			continue
		}
		if len(s.items) == s.limit {
			s.more = true
			return nil // outer decoder has already checked JSON syntax
		}
		var v song
		if err := d.Decode(&v); err != nil {
			return err
		}
		s.items = append(s.items, v)
	}
	return nil
}

// Only decode metadata used by the player. A server's file paths and artwork
// URLs must not enter a saved queue, a download record or a playback request.
type response struct {
	waveResponse
	Status        string
	Error         struct{ Code int }
	SearchResult3 struct {
		Song   songWindow
		Album  []item
		Artist []music.Named
	}
	AlbumList2 struct{ Album []item }
	Artists    struct {
		Index []struct{ Artist []music.Named }
	}
	Artist    struct{ Album []item }
	Album     struct{ Song songWindow }
	Starred2  struct{ Song songWindow }
	Playlists struct{ Playlist []playlistRecord }
	Playlist  struct {
		playlistRecord
		Entry songWindow
	}
	Song song
}

func (c *Client) tracks(songs []song) []music.Track {
	out := make([]music.Track, 0, len(songs))
	for _, s := range songs {
		id := c.id(s.ID)
		if id == "" || s.IsDir || s.IsVideo {
			continue
		}
		t := music.Track{ID: id, Title: s.Title, Starred: s.Starred != ""}
		if s.UserRating > 0 && s.UserRating <= 5 {
			t.UserRating = uint8(s.UserRating)
		}
		if s.Duration > 0 && s.Duration <= 86400 {
			t.DurationMS = int64(s.Duration * 1000)
		}
		for _, a := range s.Artists {
			if a.Name != "" {
				t.Artists = append(t.Artists, music.Named{ID: c.id(a.ID), Name: a.Name})
			}
		}
		if len(t.Artists) == 0 && s.Artist != "" {
			t.Artists = []music.Named{{ID: c.id(s.ArtistID), Name: s.Artist}}
		}
		if album := c.id(s.AlbumID); album != "" {
			t.Albums = []music.Album{{ID: album, Title: s.Album}}
		}
		out = append(out, t)
	}
	return out
}

var errPage = errors.New("Неверная страница OpenSubsonic")

func offset(page int) (int, error) {
	if page < 0 || page > 1000 {
		return 0, errPage
	}
	return page * music.PageSize, nil
}

func window[T any](values []T, start int) ([]T, bool) {
	end := min(len(values), start+music.PageSize)
	return values[min(start, end):end], end < len(values)
}

func (c *Client) albums(items []item) []music.Album {
	out := make([]music.Album, 0, len(items))
	for _, a := range items {
		if id := c.id(a.ID); id != "" {
			out = append(out, music.Album{ID: id, Title: a.Name})
		}
	}
	return out
}

func (c *Client) artists(items []music.Named) []music.Named {
	out := make([]music.Named, 0, len(items))
	for _, a := range items {
		if id := c.id(a.ID); id != "" {
			out = append(out, music.Named{ID: id, Name: a.Name})
		}
	}
	return out
}

func (c *Client) LibraryPage(ctx context.Context, kind string, page int) (music.SearchPage, error) {
	var out music.SearchPage
	start, err := offset(page)
	if err != nil {
		return out, err
	}
	switch kind {
	case "album", "recent", "frequent", "newest", "highest", "starred":
		if kind == "album" {
			kind = "alphabeticalByName"
		}
		r, err := c.get(ctx, "getAlbumList2", url.Values{"type": {kind}, "offset": {strconv.Itoa(start)}, "size": {strconv.Itoa(music.PageSize + 1)}})
		if err != nil {
			return out, err
		}
		albums, more := window(r.AlbumList2.Album, 0)
		out.Albums, out.More = c.albums(albums), more
	case "artist":
		r, err := c.get(ctx, "getArtists", nil)
		if err != nil {
			return out, err
		}
		// The protocol returns the entire alphabetic index without pagination.
		for _, group := range r.Artists.Index {
			if start >= len(group.Artist) {
				start -= len(group.Artist)
				continue
			}
			remaining := group.Artist[start:]
			start = 0
			take := min(music.PageSize-len(out.Artists), len(remaining))
			out.Artists = append(out.Artists, c.artists(remaining[:take])...)
			if take < len(remaining) {
				out.More = true
				break
			}
		}
	default:
		return out, errUnsupported
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, q string) ([]music.Track, error) {
	r, err := c.SearchPage(ctx, q, "track", 0)
	return r.Tracks, err
}

func (c *Client) SearchPage(ctx context.Context, q, kind string, page int) (music.SearchPage, error) {
	var out music.SearchPage
	start, err := offset(page)
	if err != nil || len(q) > 1000 {
		return out, errPage
	}
	switch kind {
	case "track", "artist", "album", "all":
		p := url.Values{"query": {q}}
		for _, key := range []string{"song", "artist", "album"} {
			count := 0
			if kind == "all" || kind == key || kind == "track" && key == "song" {
				count = music.PageSize + 1
			}
			p.Set(key+"Count", strconv.Itoa(count))
			p.Set(key+"Offset", strconv.Itoa(start))
		}
		r, e := c.get(ctx, "search3", p)
		if e != nil {
			return out, e
		}
		s := r.SearchResult3
		if kind == "all" || kind == "track" {
			items, more := window(s.Song.items, 0)
			out.Tracks = c.tracks(items)
			out.More = more
		}
		if kind == "all" || kind == "artist" {
			items, more := window(s.Artist, 0)
			out.Artists = c.artists(items)
			out.More = out.More || more
		}
		if kind == "all" || kind == "album" {
			items, more := window(s.Album, 0)
			out.Albums = c.albums(items)
			out.More = out.More || more
		}
	case "playlist":
	default:
		return out, errUnsupported
	}
	// search3 doesn't include playlists.
	if kind == "all" || kind == "playlist" {
		playlists, e := c.Playlists(ctx, c.account.UID)
		if e != nil {
			if kind == "playlist" || ctx.Err() != nil {
				return out, e
			}
			out.Warning = "Плейлисты OpenSubsonic недоступны"
			return out, nil
		}
		term := strings.ToLower(strings.TrimSpace(q))
		matches := playlists[:0]
		for _, p := range playlists {
			if strings.Contains(strings.ToLower(p.Title), term) {
				matches = append(matches, p)
			}
		}
		items, more := window(matches, start)
		out.Playlists = append(out.Playlists, items...)
		out.More = out.More || more
	}
	return out, nil
}

func (c *Client) AlbumPage(ctx context.Context, id music.ID, page int) ([]music.Track, bool, error) {
	start, err := offset(page)
	if err != nil {
		return nil, false, err
	}
	raw, err := c.raw(id)
	if err != nil {
		return nil, false, err
	}
	r, err := c.getWindow(ctx, "getAlbum", url.Values{"id": {raw}}, start, music.PageSize)
	if err != nil {
		return nil, false, err
	}
	return c.tracks(r.Album.Song.items), r.Album.Song.more, nil
}

func (c *Client) ArtistTracks(ctx context.Context, id music.ID, page int) ([]music.Track, bool, error) {
	start, err := offset(page)
	if err != nil {
		return nil, false, err
	}
	raw, err := c.raw(id)
	if err != nil {
		return nil, false, err
	}
	r, err := c.get(ctx, "getArtist", url.Values{"id": {raw}})
	if err != nil {
		return nil, false, err
	}
	// getTopSongs can omit unrated tracks. Walk the artist's albums instead.
	var out []music.Track
	for i, album := range r.Artist.Album {
		if album.ID == "" {
			continue
		}
		if album.SongCount > 0 && start >= album.SongCount {
			start -= album.SongCount
			continue
		}
		a, e := c.getWindow(ctx, "getAlbum", url.Values{"id": {string(album.ID)}}, start, music.PageSize-len(out))
		if e != nil {
			return nil, false, e
		}
		songs := a.Album.Song
		start -= songs.skipped
		out = append(out, c.tracks(songs.items)...)
		if songs.more || len(out) == music.PageSize {
			return out, songs.more || i+1 < len(r.Artist.Album), nil
		}
	}
	return out, false, nil
}

func (c *Client) Playlists(ctx context.Context, _ music.ID) ([]music.Playlist, error) {
	r, err := c.get(ctx, "getPlaylists", nil)
	if err != nil {
		return nil, err
	}
	out := make([]music.Playlist, 0, len(r.Playlists.Playlist))
	for _, p := range r.Playlists.Playlist {
		if v := p.playlist(c); v.Kind != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

func (c *Client) Playlist(ctx context.Context, _, id music.ID) ([]music.Track, error) {
	_, tracks, err := c.PlaylistDetails(ctx, id)
	return tracks, err
}

func (c *Client) Likes(ctx context.Context, _ music.ID) ([]music.Track, error) {
	out, _, err := c.likes(ctx, 0, 2000)
	return out, err
}

func (c *Client) LikesPage(ctx context.Context, _ music.ID, page int) ([]music.Track, bool, error) {
	start, err := offset(page)
	if err != nil {
		return nil, false, err
	}
	return c.likes(ctx, start, music.PageSize)
}

func (c *Client) likes(ctx context.Context, start, count int) ([]music.Track, bool, error) {
	r, err := c.getWindow(ctx, "getStarred2", nil, start, count)
	if err != nil {
		return nil, false, err
	}
	out := c.tracks(r.Starred2.Song.items)
	for i := range out {
		out[i].Starred = true
	}
	return out, r.Starred2.Song.more, nil
}

func (c *Client) setStar(ctx context.Context, id music.ID, method string) error {
	raw, err := c.raw(id)
	if err != nil {
		return err
	}
	_, err = c.get(ctx, method, url.Values{"id": {raw}})
	return err
}

func (c *Client) Like(ctx context.Context, _ music.ID, t music.Track) error {
	return c.setStar(ctx, t.ID, "star")
}
func (c *Client) Unlike(ctx context.Context, _ music.ID, t music.Track) error {
	return c.setStar(ctx, t.ID, "unstar")
}
