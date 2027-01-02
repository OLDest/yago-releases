// Package subsonic adapts Navidrome and other OpenSubsonic servers to YaGo.
package subsonic

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"yago/internal/httpheaders"
	"yago/internal/music"
)

var (
	errServer      = errors.New("Проверьте адрес OpenSubsonic. HTTP доступен только в локальной сети")
	errAuth        = errors.New("OpenSubsonic отклонил вход. Проверьте логин и пароль или ключ API")
	errResponse    = errors.New("OpenSubsonic вернул некорректный ответ")
	errID          = errors.New("Объект недоступен в этом профиле OpenSubsonic")
	errUnsupported = errors.New("Эта функция недоступна в OpenSubsonic")
)

type Client struct {
	base    string
	label   string
	user    string
	secret  string
	account music.Account
	http    *http.Client
}

var _ music.Backend = (*Client)(nil)

func serverURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || !httpheaders.ValidSubsonicOrigin(u) ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") ||
		strings.ContainsAny(u.Path, "\\?#%") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return nil, errServer
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return nil, errServer
		}
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/rest")
	u.RawPath = ""
	return u, nil
}

func ValidServerURL(raw string) bool {
	_, err := serverURL(raw)
	return err == nil
}

// New accepts a server base URL. With an empty username, secret is an API key.
func New(server, username, secret string) (*Client, error) {
	u, err := serverURL(server)
	if err != nil {
		return nil, err
	}
	username = strings.TrimSpace(username)
	if secret == "" || len(secret) > 4096 || len(username) > 256 {
		return nil, errAuth
	}
	principal, display := "user:"+username, username
	if username == "" {
		if u.Scheme != "https" {
			return nil, errors.New("Для ключа API OpenSubsonic нужен HTTPS")
		}
		principal, display = "key:"+secret, u.Hostname()
	}
	base := u.String()
	// Server-local IDs can coincide on different servers or in different libraries.
	scope := sha256.Sum256([]byte(base + "\x00" + principal))
	account := music.Account{UID: music.ID("subsonic-" + hex.EncodeToString(scope[:8])), Login: username, DisplayName: display}
	label := u.Host + u.Path
	if username != "" {
		label = username + " · " + label
	}
	return &Client{base: base, label: label, user: username, secret: secret, account: account,
		http: &http.Client{Timeout: 12 * time.Second,
			Transport:     &http.Transport{IdleConnTimeout: 30 * time.Second, MaxIdleConns: 2, TLSHandshakeTimeout: 10 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (c *Client) Identity() music.Account { return c.account }

func (c *Client) Account(ctx context.Context) (music.Account, error) {
	if _, err := c.get(ctx, "ping", nil); err != nil {
		return music.Account{}, err
	}
	return c.account, nil
}

func (c *Client) id(raw music.ID) music.ID {
	if raw == "" || len(raw) > 170 {
		return ""
	}
	return c.account.UID + "-" + music.ID(base64.RawURLEncoding.EncodeToString([]byte(raw)))
}

func (c *Client) raw(id music.ID) (string, error) {
	s, ok := strings.CutPrefix(string(id), string(c.account.UID)+"-")
	if !ok || s == "" || len(id) > 256 {
		return "", errID
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || c.id(music.ID(b)) != id {
		return "", errID
	}
	return string(b), nil
}

// Only create authenticated URLs at request time. Never put one in a Track,
// return a transport error containing the URL, or trust a server-supplied URL.
func (c *Client) endpoint(method string, q url.Values) string {
	if q == nil {
		q = make(url.Values, 7)
	}
	q.Set("c", "YaGo")
	q.Set("v", "1.16.1")
	q.Set("f", "json")
	if c.user == "" {
		q.Set("apiKey", c.secret)
	} else {
		var nonce [16]byte
		rand.Read(nonce[:])
		salt := hex.EncodeToString(nonce[:])
		// The Subsonic 1.13+ password protocol specifies MD5(password + salt).
		sum := md5.Sum([]byte(c.secret + salt))
		q.Set("u", c.user)
		q.Set("s", salt)
		q.Set("t", hex.EncodeToString(sum[:]))
	}
	return c.base + "/rest/" + method + ".view?" + q.Encode()
}

const responseLimit = 8 << 20

func (c *Client) get(ctx context.Context, method string, q url.Values) (*response, error) {
	return c.getWindow(ctx, method, q, 0, 2000) // YaGo playback queue limit
}

func (c *Client) getWindow(ctx context.Context, method string, q url.Values, offset, count int) (*response, error) {
	return c.request(ctx, http.MethodGet, method, q, offset, count)
}

// Writes use POST so HTTP clients do not replay a non-idempotent operation
// after a lost response. Legacy servers expect parameters in the query.
func (c *Client) post(ctx context.Context, method string, q url.Values) (*response, error) {
	return c.request(ctx, http.MethodPost, method, q, 0, 0)
}

func (c *Client) request(ctx context.Context, verb, method string, q url.Values, offset, count int) (*response, error) {
	req, err := http.NewRequestWithContext(ctx, verb, c.endpoint(method, q), nil)
	if err != nil {
		return nil, errServer
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "YaGo")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Нет соединения с OpenSubsonic. Проверьте адрес и сертификат сервера")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, errAuth
	}
	if resp.StatusCode != 200 {
		return nil, errors.New("OpenSubsonic вернул HTTP " + strconv.Itoa(resp.StatusCode))
	}
	if resp.ContentLength > responseLimit {
		return nil, errResponse
	}
	var data struct {
		Response response `json:"subsonic-response"`
	}
	data.Response.Starred2.Song = songWindow{offset: offset, limit: count}
	data.Response.Album.Song = songWindow{offset: offset, limit: count}
	data.Response.Playlist.Entry = songWindow{offset: offset, limit: count}
	data.Response.SearchResult3.Song.limit = music.PageSize + 1
	if err := json.NewDecoder(io.LimitReader(resp.Body, responseLimit)).Decode(&data); err != nil {
		return nil, errResponse
	}
	r := &data.Response
	if r.Status == "ok" {
		return r, nil
	}
	switch r.Error.Code {
	case 40, 41, 42, 43, 44:
		return nil, errAuth
	case 50:
		return nil, errors.New("Недостаточно прав в OpenSubsonic")
	case 70:
		return nil, errID
	case 20, 30:
		return nil, errors.New("Версия API OpenSubsonic несовместима")
	}
	return nil, errResponse
}
