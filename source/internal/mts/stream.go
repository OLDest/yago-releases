package mts

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"yago/internal/music"
)

var errStream = errors.New("МТС Музыка не предоставила трек. Проверьте доступность и подписку")

// Stream resolves a track using only the token verified by Account on this client.
func (c *Client) Stream(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	if !c.verified.Load() || c.closed.Load() {
		return music.StreamInfo{}, errToken
	}
	id := raw(t.ID)
	if id == "" || t.LocalURI != "" {
		return music.StreamInfo{}, errID
	}
	for _, album := range t.Albums {
		if album.ID != "" && !ValidID(album.ID) {
			return music.StreamInfo{}, errID
		}
	}
	for _, artist := range t.Artists {
		if artist.ID != "" && !ValidID(artist.ID) {
			return music.StreamInfo{}, errID
		}
	}
	if t.Available != nil && !*t.Available {
		return music.StreamInfo{}, errStream
	}
	// The resolver needs only the numeric track ID. Do not alter the queue's
	// shared album and artist slices or forward any of their service IDs.
	api := *c.api
	guard := &streamTransport{client: c}
	api.HTTP = &http.Client{Transport: guard, Timeout: c.api.HTTP.Timeout, CheckRedirect: c.api.HTTP.CheckRedirect}
	info, err := api.Stream(ctx, music.Track{ID: id}, q)
	if ctx.Err() != nil {
		return music.StreamInfo{}, ctx.Err()
	}
	if c.closed.Load() || !c.verified.Load() {
		return music.StreamInfo{}, errToken
	}
	if errors.Is(err, music.ErrQualityUnavailable) || errors.Is(err, music.ErrLosslessUnavailable) {
		return music.StreamInfo{Available: info.Available}, err
	}
	if err != nil || guard.blocked.Load() || !c.safeStreamURL(info.URL) {
		return music.StreamInfo{}, errStream
	}
	return info, nil
}

func (c *Client) safeStreamURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Fragment == "" && (u.Port() == "" || u.Port() == "443") &&
		music.Trusted(raw) && !strings.Contains(raw, c.api.Token)
}

// The shared resolver can request signed XML metadata from a CDN and retry a
// missing legacy endpoint. Never send OAuth to a CDN or retry a denied request.
type streamTransport struct {
	client  *Client
	blocked atomic.Bool
}

func (s *streamTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c := s.client
	if s.blocked.Load() || c.closed.Load() || !c.verified.Load() || !c.safeStreamURL(r.URL.String()) {
		return nil, errStream
	}
	if r.URL.Host != "api.music.yandex.net" {
		r = r.Clone(r.Context())
		r.Header.Del("Authorization")
	}
	resp, err := c.api.HTTP.Transport.RoundTrip(r)
	if err == nil && (resp.StatusCode/100 == 3 || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		s.blocked.Store(true)
		if resp.StatusCode == http.StatusUnauthorized && r.URL.Host == "api.music.yandex.net" {
			c.verified.Store(false)
		}
	}
	return resp, err
}
