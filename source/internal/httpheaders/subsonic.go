package httpheaders

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ValidSubsonicOrigin also allows personal servers on local networks without TLS.
// API keys still require HTTPS. The caller validates the path and parameters.
func ValidSubsonicOrigin(u *url.URL) bool {
	if u == nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if p := u.Port(); p != "" {
		if port, err := strconv.ParseUint(p, 10, 16); err != nil || port == 0 {
			return false
		}
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && (addr.Unmap().IsLoopback() || addr.Unmap().IsPrivate())
}

// SubsonicStreamClient handles only authenticated stream requests. A nil client
// without an error leaves the existing CDN transport and redirect policy in use.
func SubsonicStreamClient(r *http.Request) (*http.Client, error) {
	return subsonicMediaClient(r, "/rest/stream.view")
}

// SubsonicDownloadClient refuses playback URLs even if the server allows
// streaming. Offline storage requires the server's separate download permission.
func SubsonicDownloadClient(r *http.Request) (*http.Client, error) {
	return subsonicMediaClient(r, "/rest/download.view")
}

func subsonicMediaClient(r *http.Request, endpoint string) (*http.Client, error) {
	u := r.URL
	if !strings.HasSuffix(u.Path, "/rest/stream.view") && !strings.HasSuffix(u.Path, "/rest/download.view") {
		return nil, nil
	}
	if !strings.HasSuffix(u.Path, endpoint) {
		return nil, errors.New("неверный способ получения аудио Subsonic")
	}
	q, err := url.ParseQuery(u.RawQuery)
	token := q.Get("u") != "" && q.Get("s") != "" && q.Get("t") != ""
	key := q.Get("apiKey") != "" && u.Scheme == "https"
	if err != nil || !ValidSubsonicOrigin(u) || q.Get("id") == "" || q.Has("p") || (!token && !key) || (q.Has("apiKey") && !key) {
		return nil, errors.New("небезопасный адрес аудио Subsonic")
	}
	r.Header.Set("User-Agent", "YaGo")
	r.Header.Set("Accept-Encoding", "identity")
	// Do not forward credentials via redirects, Referer or an environment proxy.
	return &http.Client{
		Transport:     &http.Transport{TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// Some servers return a JSON or XML error document with HTTP 200.
func SubsonicAudioResponse(r *http.Response) bool {
	typ := strings.ToLower(r.Header.Get("Content-Type"))
	return !strings.Contains(typ, "json") && !strings.Contains(typ, "xml") && !strings.HasPrefix(typ, "text/")
}
