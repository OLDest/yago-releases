package subsonic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"yago/internal/music"
)

func (c *Client) Label() string { return c.label }

func (c *Client) Owns(id music.ID) bool {
	return id == c.account.UID || strings.HasPrefix(string(id), string(c.account.UID)+"-")
}

// Group is immutable so in-flight requests keep their own server selection.
// Only an explicit All selection fans out. Each entity stays on its own server.
type Group struct {
	servers []*Client
	account music.Account
}

func NewGroup(servers []*Client) *Group {
	if len(servers) == 0 {
		return nil
	}
	g := &Group{servers: append([]*Client(nil), servers...)}
	hash := sha256.New()
	for _, c := range servers {
		hash.Write([]byte(c.account.UID))
	}
	g.account = music.Account{UID: music.ID("subsonic-all-" + hex.EncodeToString(hash.Sum(nil)[:8])), DisplayName: "Серверы"}
	return g
}

var _ music.Backend = (*Group)(nil)

func (*Group) History(context.Context) ([]music.HistoryRef, error)             { return nil, nil }
func (*Group) Dislike(context.Context, music.ID, string, music.ID, bool) error { return errUnsupported }
func (*Group) Feedback(context.Context, string, string, string, music.Track, float64) error {
	return nil
}
func (g *Group) Identity() music.Account                        { return g.account }
func (g *Group) Account(context.Context) (music.Account, error) { return g.account, nil }
func (g *Group) target(id music.ID) *Client {
	for _, c := range g.servers {
		if c.Owns(id) {
			return c
		}
	}
	return nil
}
func (g *Group) Stream(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	if c := g.target(t.ID); c != nil {
		return c.Stream(ctx, t, q)
	}
	return music.StreamInfo{}, errID
}
func (g *Group) Playlist(ctx context.Context, owner, id music.ID) ([]music.Track, error) {
	if c := g.target(id); c != nil {
		return c.Playlist(ctx, c.account.UID, id)
	}
	return nil, errID
}
func (g *Group) Like(ctx context.Context, _ music.ID, t music.Track) error {
	if c := g.target(t.ID); c != nil {
		return c.Like(ctx, c.account.UID, t)
	}
	return errID
}
func (g *Group) Unlike(ctx context.Context, _ music.ID, t music.Track) error {
	if c := g.target(t.ID); c != nil {
		return c.Unlike(ctx, c.account.UID, t)
	}
	return errID
}
func (g *Group) AlbumPage(ctx context.Context, id music.ID, p int) ([]music.Track, bool, error) {
	if c := g.target(id); c != nil {
		return c.AlbumPage(ctx, id, p)
	}
	return nil, false, errID
}
func (g *Group) ArtistTracks(ctx context.Context, id music.ID, p int) ([]music.Track, bool, error) {
	if c := g.target(id); c != nil {
		return c.ArtistTracks(ctx, id, p)
	}
	return nil, false, errID
}
func (g *Group) Tracks(ctx context.Context, ids []string) ([]music.Track, error) {
	out := make([]music.Track, 0, len(ids))
	var last error
	var failed map[*Client]bool
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c := g.target(music.ID(id))
		if c == nil {
			last = errID
			continue
		}
		if failed[c] {
			continue
		}
		t, err := c.Tracks(ctx, []string{id})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if failed == nil {
				failed = make(map[*Client]bool)
			}
			failed[c], last = true, err
			continue
		}
		out = append(out, t...)
	}
	if len(out) == 0 {
		return nil, last
	}
	return out, nil
}
func (g *Group) HistoryTracks(ctx context.Context, refs []music.HistoryRef, p int) ([]music.Track, bool, error) {
	start, err := offset(p)
	if err != nil {
		return nil, false, err
	}
	page, more := window(refs, start)
	ids := make([]string, len(page))
	for i, r := range page {
		ids[i] = string(r.ID)
	}
	ts, err := g.Tracks(ctx, ids)
	return ts, more, err
}

// Bound concurrent JSON buffers even with many registered servers.
func (g *Group) each(ctx context.Context, f func(*Client) error) error {
	var last error
	ok := false
	for _, c := range g.servers {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := f(c); err != nil {
			last = err
		} else {
			ok = true
		}
	}
	if !ok {
		return last
	}
	return nil
}
func (g *Group) Search(ctx context.Context, q string) ([]music.Track, error) {
	r, e := g.SearchPage(ctx, q, "track", 0)
	return r.Tracks, e
}
func (g *Group) SearchPage(ctx context.Context, q, k string, p int) (music.SearchPage, error) {
	return g.combinedPage(ctx, func(c *Client) (music.SearchPage, error) { return c.SearchPage(ctx, q, k, p) })
}
func (g *Group) LibraryPage(ctx context.Context, k string, p int) (music.SearchPage, error) {
	return g.combinedPage(ctx, func(c *Client) (music.SearchPage, error) { return c.LibraryPage(ctx, k, p) })
}
func (g *Group) combinedPage(ctx context.Context, f func(*Client) (music.SearchPage, error)) (music.SearchPage, error) {
	var out music.SearchPage
	err := g.each(ctx, func(c *Client) error {
		r, e := f(c)
		if e != nil {
			out.Warning = "Часть серверов недоступна"
			return e
		}
		out.More = out.More || r.More
		out.Tracks = append(out.Tracks, r.Tracks...)
		out.Playlists = append(out.Playlists, r.Playlists...)
		out.Artists = append(out.Artists, r.Artists...)
		out.Albums = append(out.Albums, r.Albums...)
		return nil
	})
	return out, err
}
func (g *Group) LikesPage(ctx context.Context, _ music.ID, p int) ([]music.Track, bool, error) {
	var more bool
	var ts []music.Track
	err := g.each(ctx, func(c *Client) error {
		part, m, e := c.LikesPage(ctx, c.account.UID, p)
		if e == nil {
			more = more || m
			ts = append(ts, part...)
		}
		return e
	})
	return ts, more, err
}
func (g *Group) Likes(ctx context.Context, _ music.ID) ([]music.Track, error) {
	var ts []music.Track
	err := g.each(ctx, func(c *Client) error {
		part, _, e := c.likes(ctx, 0, 2000/len(g.servers))
		if e == nil {
			ts = append(ts, part...)
		}
		return e
	})
	return ts, err
}
func (g *Group) Playlists(ctx context.Context, _ music.ID) ([]music.Playlist, error) {
	var ps []music.Playlist
	err := g.each(ctx, func(c *Client) error {
		part, e := c.Playlists(ctx, c.account.UID)
		if e == nil {
			ps = append(ps, part...)
		}
		return e
	})
	return ps, err
}
func (g *Group) Suggest(ctx context.Context, q string) ([]string, error) {
	var out []string
	err := g.each(ctx, func(c *Client) error {
		if len(out) >= 5 {
			return nil
		}
		items, e := c.Suggest(ctx, q)
		if e == nil {
			out = append(out, items[:min(len(items), 5-len(out))]...)
		}
		return e
	})
	return out, err
}
func (g *Group) WaveOptions(ctx context.Context) ([]music.WaveOption, error) {
	var out []music.WaveOption
	seen := map[[2]string]bool{}
	err := g.each(ctx, func(c *Client) error {
		opts, e := c.WaveOptions(ctx)
		for _, o := range opts {
			key := [2]string{o.Group, o.Seed}
			if !seen[key] && len(out) < 2048 {
				seen[key] = true
				out = append(out, o)
			}
		}
		return e
	})
	return out, err
}
func (g *Group) WaveWithSeeds(ctx context.Context, session string, queue, seeds []string) (music.Wave, error) {
	for _, seed := range seeds {
		kind, id, _ := strings.Cut(seed, ":")
		if (kind == "track" || kind == "artist" || kind == "album") && music.IsSubsonic(music.ID(id)) {
			c := g.target(music.ID(id))
			if c == nil {
				return music.Wave{}, errID
			}
			return c.WaveWithSeeds(ctx, session, queue, seeds)
		}
	}
	var out music.Wave
	var parts []music.Wave
	err := g.each(ctx, func(c *Client) error {
		w, e := c.WaveWithSeeds(ctx, "", queue, seeds)
		if e == nil && len(w.Sequence) > 0 {
			parts = append(parts, w)
		}
		return e
	})
	if err != nil {
		return out, err
	}
	if len(parts) == 0 {
		return out, errors.New("Нет подходящих треков на серверах")
	}
	out.Session, out.Batch = "subsonic-wave:group", "servers"
	for i := 0; len(out.Sequence) < music.PageSize; i++ {
		n := len(out.Sequence)
		for _, w := range parts {
			if i < len(w.Sequence) && len(out.Sequence) < music.PageSize {
				out.Sequence = append(out.Sequence, w.Sequence[i])
			}
		}
		if len(out.Sequence) == n {
			break
		}
	}
	return out, nil
}
