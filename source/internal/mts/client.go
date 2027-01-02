// Package mts provides authenticated KION Music (МТС Музыка) access.
package mts

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"yago/internal/music"
)

// KION's ya_token uses the Yandex Music API. Keep its credentials
// and namespaced IDs separate from the user's normal Yandex profile.
type Client struct {
	api      *music.API
	verified atomic.Bool
	closed   atomic.Bool
}

var (
	errToken = errors.New("Проверьте токен МТС Музыки")
	errID    = errors.New("Неверный идентификатор МТС Музыки")
)

const MaxTokenBytes = 8192

// ValidTokenText checks the transport format, not the account.
func ValidTokenText(token string) bool {
	if len(token) == 0 || len(token) > MaxTokenBytes {
		return false
	}
	for _, ch := range token {
		if ch < '!' || ch > '~' {
			return false
		}
	}
	return true
}

func New(token string) *Client {
	token = strings.TrimSpace(token)
	if !ValidTokenText(token) {
		return &Client{}
	}
	return &Client{api: &music.API{
		Base:  music.Base,
		Token: token,
		HTTP: &http.Client{
			Timeout:       20 * time.Second,
			Transport:     &http.Transport{MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}}
}

func (c *Client) Close() {
	c.closed.Store(true)
	if c.api != nil {
		c.api.HTTP.CloseIdleConnections()
	}
}

func failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, music.ErrYandexUnauthorized) {
		return errToken
	}
	return errors.New("Не удалось получить данные МТС Музыки. Проверьте подключение и токен")
}

func (c *Client) Account(ctx context.Context) (music.Account, error) {
	if c.api == nil || c.closed.Load() {
		return music.Account{}, errToken
	}
	a, err := c.api.Account(ctx)
	if err != nil {
		c.verified.Store(false)
		return music.Account{}, failure(ctx, err)
	}
	a.UID = scoped(a.UID)
	if a.UID == "" || c.closed.Load() {
		c.verified.Store(false)
		return music.Account{}, errToken
	}
	if a.DisplayName == "" {
		a.DisplayName = "МТС Музыка"
	}
	c.verified.Store(true)
	return a, nil
}

func (c *Client) SearchPage(ctx context.Context, query, kind string, page int) (music.SearchPage, error) {
	if c.api == nil || c.closed.Load() {
		return music.SearchPage{}, errToken
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return music.SearchPage{}, errors.New("Введите название трека или исполнителя")
	}
	result, err := c.api.SearchPage(ctx, query, kind, page)
	if err != nil {
		return music.SearchPage{}, failure(ctx, err)
	}
	result.Tracks = tracks(result.Tracks)
	artists := result.Artists[:0]
	for _, a := range result.Artists {
		a.ID = scoped(a.ID)
		if a.ID != "" {
			artists = append(artists, a)
		}
	}
	result.Artists = artists
	albums := result.Albums[:0]
	for _, a := range result.Albums {
		a.ID = scoped(a.ID)
		if a.ID != "" {
			albums = append(albums, a)
		}
	}
	result.Albums = albums
	lists := result.Playlists[:0]
	for _, p := range result.Playlists {
		p.Owner.UID = scoped(p.Owner.UID)
		p.Kind = scoped(p.Kind)
		p.ReadOnly = true
		if p.Kind != "" && p.Owner.UID != "" {
			lists = append(lists, p)
		}
	}
	result.Playlists = lists
	return result, nil
}

func (c *Client) LikesPage(ctx context.Context, uid music.ID, page int) ([]music.Track, bool, error) {
	if c.api == nil || c.closed.Load() {
		return nil, false, errToken
	}
	owner := raw(uid)
	if owner == "" {
		return nil, false, errID
	}
	list, more, err := c.api.LikesPage(ctx, owner, page)
	if err != nil {
		return nil, false, failure(ctx, err)
	}
	list = tracks(list)
	for i := range list {
		list[i].Starred = true
	}
	return list, more, nil
}

func (c *Client) Playlists(ctx context.Context, uid music.ID) ([]music.Playlist, error) {
	if c.api == nil || c.closed.Load() {
		return nil, errToken
	}
	owner := raw(uid)
	if owner == "" {
		return nil, errID
	}
	list, err := c.api.Playlists(ctx, owner)
	if err != nil {
		return nil, failure(ctx, err)
	}
	out := list[:0]
	for _, p := range list {
		if p.Owner.UID == "" {
			p.Owner.UID = owner
		}
		p.Owner.UID, p.Kind = scoped(p.Owner.UID), scoped(p.Kind)
		p.ReadOnly = true
		if p.Owner.UID != "" && p.Kind != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *Client) Playlist(ctx context.Context, uid, kind music.ID) ([]music.Track, error) {
	if c.api == nil || c.closed.Load() {
		return nil, errToken
	}
	owner, id := raw(uid), raw(kind)
	if owner == "" || id == "" {
		return nil, errID
	}
	list, err := c.api.Playlist(ctx, owner, id)
	if err != nil {
		return nil, failure(ctx, err)
	}
	return tracks(list), nil
}

func scoped(id music.ID) music.ID {
	if len(id) == 0 || len(id) > 20 || id[0] == '0' {
		return ""
	}
	n, err := strconv.ParseUint(string(id), 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return "mts-" + id
}

func raw(id music.ID) music.ID {
	digits, ok := strings.CutPrefix(string(id), "mts-")
	if !ok || scoped(music.ID(digits)) == "" {
		return ""
	}
	return music.ID(digits)
}

// ValidID accepts only a namespaced MTS account, track, album or artist ID.
func ValidID(id music.ID) bool { return raw(id) != "" }

func tracks(list []music.Track) []music.Track {
	out := list[:0]
	for _, t := range list {
		t.ID = scoped(t.ID)
		if t.ID == "" || t.Title == "" {
			continue
		}
		t.LocalURI, t.CoverURI = "", ""
		for i := range t.Artists {
			t.Artists[i].ID = scoped(t.Artists[i].ID)
		}
		for i := range t.Albums {
			t.Albums[i].ID = scoped(t.Albums[i].ID)
		}
		out = append(out, t)
	}
	clear(list[len(out):])
	return out
}
