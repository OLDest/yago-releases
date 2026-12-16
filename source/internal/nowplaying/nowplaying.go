// Package nowplaying publishes playback metadata to the operating system
// media integration and routes remote control commands back to the player.
package nowplaying

import (
	"context"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Track describes the track shown in system media UI.
type Track struct {
	Title, Artist, Album string
	DurationSec         float64
	ArtworkURL          string
}

var (
	mu          sync.Mutex
	emitFn      func(string)
	started     bool
	lastKey     string
	lastPlaying bool
	lastPos     float64
	lastAt      time.Time
	lastTrack   Track
	lastPubPlay bool

	artCache   = map[string][]byte{}
	artLoading bool
)

// Start registers remote commands; emit receives player commands such as
// "toggle", "next", "previous", "play", "pause" and "seek <seconds>".
func Start(_ context.Context, emit func(string)) error {
	mu.Lock()
	defer mu.Unlock()
	if started {
		return nil
	}
	if err := platformStart(); err != nil {
		return err
	}
	emitFn = emit
	started = true
	return nil
}

// Publish updates the system media UI. Calls are cheap and deduplicated:
// while the same track keeps playing at the expected pace, nothing is sent
// to the platform.
func Publish(t Track, playing bool, position float64) {
	mu.Lock()
	if !started {
		mu.Unlock()
		return
	}
	key := t.Title + "\x00" + t.Artist + "\x00" + t.Album + "\x00" + strconv.FormatFloat(t.DurationSec, 'f', 3, 64) + "\x00" + t.ArtworkURL
	if key == lastKey && playing == lastPlaying {
		rate := 0.0
		if playing {
			rate = 1
		}
		expected := lastPos + rate*time.Since(lastAt).Seconds()
		if math.Abs(expected-position) < 1.5 {
			mu.Unlock()
			return
		}
	}
	platformPublish(t, playing, position)
	lastKey, lastPlaying, lastPos, lastAt = key, playing, position, time.Now()
	lastTrack, lastPubPlay = t, playing
	mu.Unlock()

	requestArtwork(t.ArtworkURL)
}

// forceRepublishLocked re-sends the full dictionary right after the artwork
// changes, instead of waiting for the next (possibly rare) player tick.
func forceRepublishLocked() {
	if lastKey == "" {
		return
	}
	rate := 0.0
	if lastPubPlay {
		rate = 1
	}
	pos := lastPos + rate*time.Since(lastAt).Seconds()
	platformPublish(lastTrack, lastPubPlay, pos)
	lastKey = ""
	lastPos, lastAt = pos, time.Now()
}

// artworkURL turns a service cover URI into a fetchable https URL.
// Yandex cover URIs end with the "%%" size placeholder, e.g.
// music-avatars.music.yandex.net/get-music-content/.../%%
func artworkURL(uri string) string {
	if uri == "" {
		return ""
	}
	u := uri
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	if strings.Contains(u, "%%") {
		u = strings.ReplaceAll(u, "%%", "400x400")
	}
	return u
}

// requestArtwork installs the cover for the current track: from cache
// immediately, otherwise loads in background. Either way the card is
// re-published right away so the artwork shows without waiting for a tick.
func requestArtwork(rawURL string) {
	url := artworkURL(rawURL)
	if url == "" {
		return
	}
	mu.Lock()
	if data, ok := artCache[url]; ok {
		platformSetArtwork(data)
		forceRepublishLocked()
		mu.Unlock()
		return
	}
	if artLoading {
		mu.Unlock()
		return
	}
	artLoading = true
	mu.Unlock()

	go func() {
		data, err := fetchArtwork(url)
		mu.Lock()
		artLoading = false
		if err != nil {
			log.Printf("nowplaying: artwork fetch %s failed: %v", url, err)
		} else if len(data) > 0 {
			artCache[url] = data
			if len(artCache) > 12 {
				for k := range artCache {
					delete(artCache, k)
					if len(artCache) <= 12 {
						break
					}
				}
			}
			platformSetArtwork(data)
			log.Printf("nowplaying: artwork set %s", url)
			forceRepublishLocked()
		}
		mu.Unlock()
	}()
}

func fetchArtwork(url string) ([]byte, error) {
	client := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, io.ErrUnexpectedEOF
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}
