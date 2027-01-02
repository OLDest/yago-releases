package subsonic

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"yago/internal/music"
)

type playlistRecord struct {
	ID        music.ID
	Name      string
	SongCount int
	Owner     string
	Changed   string
	ReadOnly  bool
}

func (p playlistRecord) readOnly(c *Client) bool {
	// API keys need not expose a username. The server still authorizes every write.
	return p.ReadOnly || p.Owner != "" && c.user != "" && !strings.EqualFold(p.Owner, c.user)
}

func (p playlistRecord) playlist(c *Client) music.Playlist {
	v := music.Playlist{Kind: c.id(p.ID), Title: p.Name, TrackCount: p.SongCount, ReadOnly: p.readOnly(c), Changed: p.Changed}
	v.Owner.UID = c.account.UID
	return v
}

const PlaylistWindowSize = 2000 // YaGo playback queue capacity

func (c *Client) PlaylistDetails(ctx context.Context, id music.ID) (music.Playlist, []music.Track, error) {
	p, tracks, _, err := c.PlaylistWindow(ctx, id, 0)
	return p, tracks, err
}

// PlaylistWindow retains only one queue worth of rows and the revision of that
// same response. A legacy response without an ID is playable but not editable.
func (c *Client) PlaylistWindow(ctx context.Context, id music.ID, page int) (music.Playlist, []music.Track, bool, error) {
	if page < 0 || page > 1000 {
		return music.Playlist{}, nil, false, errPage
	}
	raw, err := c.raw(id)
	if err != nil {
		return music.Playlist{}, nil, false, err
	}
	r, err := c.getWindow(ctx, "getPlaylist", url.Values{"id": {raw}}, page*PlaylistWindowSize, PlaylistWindowSize)
	if err != nil {
		return music.Playlist{}, nil, false, err
	}
	p := r.Playlist.playlist(c)
	if p.Kind != "" && p.Kind != id {
		return music.Playlist{}, nil, false, errResponse
	}
	if p.Kind == "" || p.Title == "" {
		p.ReadOnly = true
	}
	return p, c.tracks(r.Playlist.Entry.items), r.Playlist.Entry.more, nil
}

var (
	errPlaylistReadOnly = errors.New("Плейлист доступен только для чтения")
	errPlaylistChanged  = errors.New("Плейлист изменился. Откройте его заново")
	errPlaylistExists   = errors.New("Плейлист с таким названием уже есть")
	errSongExists       = errors.New("Этот трек уже есть в плейлисте")
)

func (c *Client) PlaylistPage(ctx context.Context, id music.ID, page int) ([]music.Track, bool, error) {
	start, err := offset(page)
	if err != nil {
		return nil, false, err
	}
	raw, err := c.raw(id)
	if err != nil {
		return nil, false, err
	}
	r, err := c.getWindow(ctx, "getPlaylist", url.Values{"id": {raw}}, start, music.PageSize)
	if err != nil {
		return nil, false, err
	}
	entries := r.Playlist.Entry
	return c.tracks(entries.items), entries.more, nil
}

func (c *Client) checkPlaylistName(ctx context.Context, name string, except music.ID) error {
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 120 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("Введите название плейлиста от 1 до 120 символов")
	}
	lists, err := c.Playlists(ctx, c.account.UID)
	if err != nil {
		return err
	}
	for _, p := range lists {
		if p.Kind != except && strings.EqualFold(strings.TrimSpace(p.Title), name) {
			return errPlaylistExists
		}
	}
	return nil
}

func (c *Client) CreatePlaylist(ctx context.Context, name string, song music.ID) error {
	name = strings.TrimSpace(name)
	// Never send playlistId here: that variant replaces every existing entry.
	q := url.Values{"name": {name}}
	if song != "" {
		id, err := c.raw(song)
		if err != nil {
			return err
		}
		q.Set("songId", id)
	}
	if err := c.checkPlaylistName(ctx, name, ""); err != nil {
		return err
	}
	_, err := c.post(ctx, "createPlaylist", q)
	return err
}

// OpenSubsonic has no conditional writes. Check the snapshot immediately before
// sending a single delta and never retry a write after an ambiguous response.
func (c *Client) playlistSnapshot(ctx context.Context, p music.Playlist, start int) (string, songWindow, error) {
	if p.ReadOnly {
		return "", songWindow{}, errPlaylistReadOnly
	}
	raw, err := c.raw(p.Kind)
	if err != nil || p.Owner.UID != c.account.UID {
		return "", songWindow{}, errID
	}
	r, err := c.getWindow(ctx, "getPlaylist", url.Values{"id": {raw}}, start, PlaylistWindowSize)
	if err != nil {
		return "", songWindow{}, err
	}
	now := r.Playlist
	if now.readOnly(c) {
		return "", songWindow{}, errPlaylistReadOnly
	}
	if string(now.ID) != raw || now.Name != p.Title || now.SongCount != p.TrackCount ||
		p.Changed != "" && now.Changed != p.Changed {
		return "", songWindow{}, errPlaylistChanged
	}
	return raw, now.Entry, nil
}

func (c *Client) RenamePlaylist(ctx context.Context, p music.Playlist, name string) error {
	name = strings.TrimSpace(name)
	if name == p.Title {
		return errors.New("Название осталось прежним")
	}
	if _, err := c.raw(p.Kind); err != nil || p.Owner.UID != c.account.UID {
		return errID
	}
	if err := c.checkPlaylistName(ctx, name, p.Kind); err != nil {
		return err
	}
	raw, _, err := c.playlistSnapshot(ctx, p, 0)
	if err != nil {
		return err
	}
	_, err = c.post(ctx, "updatePlaylist", url.Values{"playlistId": {raw}, "name": {name}})
	return err
}

func (c *Client) DeletePlaylist(ctx context.Context, p music.Playlist) error {
	raw, _, err := c.playlistSnapshot(ctx, p, 0)
	if err != nil {
		return err
	}
	_, err = c.post(ctx, "deletePlaylist", url.Values{"id": {raw}})
	return err
}

func (c *Client) AddPlaylistTrack(ctx context.Context, p music.Playlist, song music.ID) error {
	id, err := c.raw(song)
	if err != nil {
		return err
	}
	for start := 0; ; {
		raw, entries, err := c.playlistSnapshot(ctx, p, start)
		if err != nil {
			return err
		}
		for _, s := range entries.items {
			if string(s.ID) == id {
				return errSongExists
			}
		}
		start += len(entries.items)
		if entries.more {
			continue
		}
		if start != p.TrackCount {
			return errPlaylistChanged
		}
		_, err = c.post(ctx, "updatePlaylist", url.Values{"playlistId": {raw}, "songIdToAdd": {id}})
		return err
	}
}

func (c *Client) RemovePlaylistTrack(ctx context.Context, p music.Playlist, visible []music.ID, index int) error {
	return c.RemovePlaylistTrackFromWindow(ctx, p, visible, index, 0)
}

// Reconcile the entire visible window, including repeated songs and any
// non-playable entries skipped by tracks. The server expects an absolute index.
func (c *Client) RemovePlaylistTrackFromWindow(ctx context.Context, p music.Playlist, visible []music.ID, index, page int) error {
	if index < 0 || index >= len(visible) || page < 0 || page > 1000 {
		return errPlaylistChanged
	}
	start := page * PlaylistWindowSize
	raw, entries, err := c.playlistSnapshot(ctx, p, start)
	if err != nil {
		return err
	}
	position, row := -1, 0
	for i, s := range entries.items {
		id := c.id(s.ID)
		if id == "" || s.IsDir || s.IsVideo {
			continue
		}
		if row >= len(visible) || visible[row] != id {
			return errPlaylistChanged
		}
		if row == index {
			position = start + i
		}
		row++
	}
	if row != len(visible) || position < 0 {
		return errPlaylistChanged
	}
	_, err = c.post(ctx, "updatePlaylist", url.Values{
		"playlistId": {raw}, "songIndexToRemove": {strconv.Itoa(position)},
	})
	return err
}
