package subsonic

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"yago/internal/music"
)

func (c *Client) getSong(ctx context.Context, raw string) (song, error) {
	r, err := c.get(ctx, "getSong", url.Values{"id": {raw}})
	if err != nil {
		return song{}, err
	}
	if string(r.Song.ID) != raw {
		return song{}, errID
	}
	return r.Song, nil
}

func (c *Client) Tracks(ctx context.Context, ids []string) ([]music.Track, error) {
	out := make([]music.Track, 0, len(ids))
	for _, id := range ids {
		key, _, _ := strings.Cut(id, ":")
		raw, err := c.raw(music.ID(key))
		if err != nil {
			return nil, err
		}
		s, err := c.getSong(ctx, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, c.tracks([]song{s})...)
	}
	return out, nil
}

func (c *Client) Stream(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	return c.resolve(ctx, t, q, "stream")
}

// Download deliberately uses the server's separate offline permission. Never
// substitute a stream when a server denies a download.
func (c *Client) Download(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	return c.resolve(ctx, t, q, "download")
}

func (c *Client) resolve(ctx context.Context, t music.Track, q music.Quality, method string) (music.StreamInfo, error) {
	if err := ctx.Err(); err != nil {
		return music.StreamInfo{}, err
	}
	raw, err := c.raw(t.ID)
	if err != nil {
		return music.StreamInfo{}, err
	}
	params := url.Values{"id": {raw}}
	info := music.StreamInfo{Codec: "mp3", Available: []music.Quality{music.Normal, music.High}}
	q = music.NormalizeQuality(q)
	if q == music.Lossless {
		// Request the original only when it matches YaGo's lossless decoder.
		s, err := c.getSong(ctx, raw)
		if err != nil {
			return music.StreamInfo{}, err
		}
		if strings.EqualFold(s.Suffix, "flac") {
			if method == "stream" {
				params.Set("format", "raw")
			}
			info.Codec, info.Bitrate = "flac", s.BitRate
			info.Available = append(info.Available, music.Lossless)
		} else {
			info.Fallback = true
			q = music.High
		}
	}
	if info.Codec == "mp3" {
		params.Set("format", "mp3")
		// Navidrome accepts bitrate on downloads. Other servers may ignore
		// transcoding hints and provide the original file instead.
		if method == "download" {
			params.Set("bitrate", strconv.Itoa(int(q)))
		} else {
			params.Set("maxBitRate", strconv.Itoa(int(q)))
		}
	}
	info.URL = c.endpoint(method, params)
	return info, nil
}

func (c *Client) Suggest(ctx context.Context, q string) ([]string, error) {
	r, err := c.get(ctx, "search3", url.Values{"query": {q}, "artistCount": {"0"}, "albumCount": {"0"}, "songCount": {"5"}})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range r.SearchResult3.Song.items {
		if s.Title != "" {
			out = append(out, s.Title)
		}
		if len(out) >= 5 {
			break
		}
	}
	return out, nil
}

// The standard API has no account play-history feed. YaGo adds its local history.
func (*Client) History(context.Context) ([]music.HistoryRef, error) { return nil, nil }
func (c *Client) HistoryTracks(ctx context.Context, refs []music.HistoryRef, page int) ([]music.Track, bool, error) {
	start, err := offset(page)
	if err != nil {
		return nil, false, err
	}
	items, more := window(refs, start)
	ids := make([]string, 0, len(items))
	for _, r := range items {
		ids = append(ids, string(r.ID))
	}
	ts, err := c.Tracks(ctx, ids)
	return ts, more, err
}

func (*Client) Dislike(context.Context, music.ID, string, music.ID, bool) error {
	return errUnsupported
}
func (*Client) Feedback(context.Context, string, string, string, music.Track, float64) error {
	return nil
}
