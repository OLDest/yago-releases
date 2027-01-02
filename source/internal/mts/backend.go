package mts

import (
	"context"
	"strings"
	"yago/internal/music"
)

var _ music.Backend = (*Client)(nil)

// MTSBackend marks the only provider allowed to unwrap MTS identifiers.
func (c *Client) MTSBackend() {}
func (c *Client) ready() bool { return c.api != nil && c.verified.Load() && !c.closed.Load() }
func resultError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	return failure(ctx, err)
}

func (c *Client) Search(ctx context.Context, q string) ([]music.Track, error) {
	p, e := c.SearchPage(ctx, q, "track", 0)
	return p.Tracks, e
}

func (c *Client) Suggest(ctx context.Context, q string) ([]string, error) {
	if !c.ready() {
		return nil, errToken
	}
	v, e := c.api.Suggest(ctx, q)
	return v, resultError(ctx, e)
}

func (c *Client) Likes(ctx context.Context, uid music.ID) ([]music.Track, error) {
	if !c.ready() || raw(uid) == "" {
		return nil, errID
	}
	v, e := c.api.Likes(ctx, raw(uid))
	if e != nil {
		return nil, failure(ctx, e)
	}
	v = tracks(v)
	for i := range v {
		v[i].Starred = true
	}
	return v, nil
}

func rawRef(ref string) string {
	a, b, ok := strings.Cut(ref, ":")
	id := raw(music.ID(a))
	if id == "" {
		return ""
	}
	if !ok {
		return string(id)
	}
	album := raw(music.ID(b))
	if album == "" {
		return ""
	}
	return string(id) + ":" + string(album)
}

func (c *Client) Tracks(ctx context.Context, ids []string) ([]music.Track, error) {
	if !c.ready() {
		return nil, errToken
	}
	refs := make([]string, len(ids))
	for i, id := range ids {
		refs[i] = rawRef(id)
		if refs[i] == "" {
			return nil, errID
		}
	}
	v, e := c.api.Tracks(ctx, refs)
	return tracks(v), resultError(ctx, e)
}

func (c *Client) AlbumPage(ctx context.Context, id music.ID, page int) ([]music.Track, bool, error) {
	if !c.ready() || raw(id) == "" {
		return nil, false, errID
	}
	v, m, e := c.api.AlbumPage(ctx, raw(id), page)
	return tracks(v), m, resultError(ctx, e)
}

func (c *Client) ArtistTracks(ctx context.Context, id music.ID, page int) ([]music.Track, bool, error) {
	if !c.ready() || raw(id) == "" {
		return nil, false, errID
	}
	v, m, e := c.api.ArtistTracks(ctx, raw(id), page)
	return tracks(v), m, resultError(ctx, e)
}

func (c *Client) History(ctx context.Context) ([]music.HistoryRef, error) {
	if !c.ready() {
		return nil, errToken
	}
	v, e := c.api.History(ctx)
	if e != nil {
		return nil, failure(ctx, e)
	}
	out := v[:0]
	for _, r := range v {
		r.ID = scoped(r.ID)
		r.AlbumID = scoped(r.AlbumID)
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

func (c *Client) HistoryTracks(ctx context.Context, refs []music.HistoryRef, page int) ([]music.Track, bool, error) {
	if !c.ready() {
		return nil, false, errToken
	}
	v := append([]music.HistoryRef(nil), refs...)
	for i, r := range v {
		v[i].ID = raw(r.ID)
		v[i].AlbumID = raw(r.AlbumID)
		if v[i].ID == "" || r.AlbumID != "" && v[i].AlbumID == "" {
			return nil, false, errID
		}
	}
	ts, m, e := c.api.HistoryTracks(ctx, v, page)
	return tracks(ts), m, resultError(ctx, e)
}

func rawTrack(t music.Track) (music.Track, error) {
	out := music.Track{ID: raw(t.ID)}
	for _, a := range t.Artists {
		if a.ID != "" && !ValidID(a.ID) {
			return music.Track{}, errID
		}
	}
	for _, a := range t.Albums {
		if a.ID != "" && !ValidID(a.ID) {
			return music.Track{}, errID
		}
	}
	if out.ID == "" || t.LocalURI != "" {
		return music.Track{}, errID
	}
	if len(t.Albums) > 0 && t.Albums[0].ID != "" {
		id := raw(t.Albums[0].ID)
		out.Albums = []music.Album{{ID: id}}
	}
	return out, nil
}

func (c *Client) Like(ctx context.Context, uid music.ID, t music.Track) error {
	v, e := rawTrack(t)
	if e != nil || !c.ready() || raw(uid) == "" {
		return errID
	}
	return resultError(ctx, c.api.Like(ctx, raw(uid), v))
}

func (c *Client) Unlike(ctx context.Context, uid music.ID, t music.Track) error {
	v, e := rawTrack(t)
	if e != nil || !c.ready() || raw(uid) == "" {
		return errID
	}
	return resultError(ctx, c.api.Unlike(ctx, raw(uid), v))
}

func (c *Client) Dislike(ctx context.Context, uid music.ID, kind string, id music.ID, remove bool) error {
	if !c.ready() || raw(uid) == "" || raw(id) == "" {
		return errID
	}
	return resultError(ctx, c.api.Dislike(ctx, raw(uid), kind, raw(id), remove))
}

const wavePrefix = "kion/"

func (c *Client) WaveWithSeeds(ctx context.Context, session string, queue, seeds []string) (music.Wave, error) {
	if !c.ready() {
		return music.Wave{}, errToken
	}
	if session != "" && !strings.HasPrefix(session, wavePrefix) {
		return music.Wave{}, errID
	}
	var recent, options []string
	for _, ref := range queue {
		if id := rawRef(ref); id != "" {
			recent = append(recent, id)
		}
	}
	for _, seed := range seeds {
		kind, id, _ := strings.Cut(seed, ":")
		switch kind {
		case "track", "artist", "album", "playlist":
			v := rawRef(id)
			if v == "" {
				return music.Wave{}, errID
			}
			seed = kind + ":" + v
		case "zvuk", "subsonic":
			continue
		}
		options = append(options, seed)
	}
	w, e := c.api.WaveWithSeeds(ctx, strings.TrimPrefix(session, wavePrefix), recent, options)
	if e != nil {
		return music.Wave{}, failure(ctx, e)
	}
	if w.Session != "" {
		w.Session = wavePrefix + w.Session
	}
	out := w.Sequence[:0]
	for _, item := range w.Sequence {
		v := tracks([]music.Track{item.Track})
		if len(v) > 0 {
			item.Track = v[0]
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return music.Wave{}, errID
	}
	w.Sequence = out
	return w, nil
}

func (c *Client) Feedback(ctx context.Context, session, batch, kind string, t music.Track, played float64) error {
	if !c.ready() || !strings.HasPrefix(session, wavePrefix) {
		return errID
	}
	if t.ID != "" {
		v, e := rawTrack(t)
		if e != nil {
			return e
		}
		t = v
	}
	return resultError(ctx, c.api.Feedback(ctx, strings.TrimPrefix(session, wavePrefix), batch, kind, t, played))
}

func (c *Client) WaveOptions(ctx context.Context) ([]music.WaveOption, error) {
	if !c.ready() {
		return nil, errToken
	}
	v, e := c.api.WaveOptions(ctx)
	return v, resultError(ctx, e)
}
