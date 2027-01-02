package subsonic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"yago/internal/music"
)

const waveLimit = 128

type waveResponse struct {
	RandomSongs   struct{ Song waveSongs }
	SimilarSongs2 struct{ Song waveSongs }
	Genres        struct{ Genre genres }
}

type waveSongs []song

func (ss *waveSongs) UnmarshalJSON(data []byte) error {
	window := songWindow{limit: waveLimit}
	if err := window.UnmarshalJSON(data); err != nil {
		return err
	}
	*ss = window.items
	return nil
}

type genres []string

func validGenre(s string) bool {
	return s != "" && len(s) <= 128 && !strings.Contains(s, "|") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Only keep the names used in the selector. Counts and server IDs are unnecessary.
func (g *genres) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil {
		return err
	}
	if start == nil {
		return nil
	}
	if start != json.Delim('[') {
		return errResponse
	}
	seen := map[string]bool{}
	for d.More() && len(*g) < 512 {
		var entry struct{ Value string }
		if err := d.Decode(&entry); err != nil {
			return err
		}
		s := strings.TrimSpace(entry.Value)
		if validGenre(s) && !seen[s] {
			*g = append(*g, s)
			seen[s] = true
		}
	}
	return nil
}

func (c *Client) WaveOptions(ctx context.Context) ([]music.WaveOption, error) {
	r, err := c.get(ctx, "getGenres", nil)
	if err != nil {
		return nil, err
	}
	out := []music.WaveOption{{Group: "serverGenre", Name: "Любой жанр"}}
	for _, genre := range r.Genres.Genre {
		out = append(out, music.WaveOption{Group: "serverGenre", Name: genre, Seed: "subsonic:genre:" + genre})
	}
	out = append(out, music.WaveOption{Group: "years", Name: "Любые годы"})
	for decade := time.Now().Year() / 10 * 10; decade >= 1950; decade -= 10 {
		out = append(out, music.WaveOption{Group: "years", Name: fmt.Sprintf("%d-е", decade), Seed: fmt.Sprintf("subsonic:years:%d-%d", decade, decade+9)})
	}
	return out, nil
}

var errFilter = errors.New("Проверьте фильтры волны Subsonic")

// getRandomSongs accepts only one genre at a time. Rotate through the user's
// genres, starting at a random one, and never fall back to an unfiltered request.
func (c *Client) WaveWithSeeds(ctx context.Context, _ string, queue, seeds []string) (music.Wave, error) {
	var selected []string
	params := make(url.Values)
	var entity, source string
	for _, seed := range seeds {
		switch {
		case seed == "" || seed == "subsonic:random":
		case strings.HasPrefix(seed, "subsonic:genre:"):
			s := strings.TrimPrefix(seed, "subsonic:genre:")
			if !validGenre(s) || len(selected) >= music.MaxWaveGenres {
				return music.Wave{}, errFilter
			}
			selected = append(selected, s)
		case strings.HasPrefix(seed, "subsonic:years:"):
			from, to, _ := strings.Cut(strings.TrimPrefix(seed, "subsonic:years:"), "-")
			lo, e1 := strconv.Atoi(from)
			hi, e2 := strconv.Atoi(to)
			if e1 != nil || e2 != nil || len(from) != 4 || len(to) != 4 || lo < 1000 || hi < lo {
				return music.Wave{}, errFilter
			}
			params.Set("fromYear", from)
			params.Set("toYear", to)
		default:
			kind, id, _ := strings.Cut(seed, ":")
			if entity != "" || kind != "artist" && kind != "track" && kind != "album" {
				return music.Wave{}, errFilter
			}
			raw, err := c.raw(music.ID(id))
			if err != nil {
				return music.Wave{}, err
			}
			entity, source = kind, raw
		}
	}
	seen := make(map[music.ID]bool)
	for _, ref := range queue[max(0, len(queue)-96):] {
		id, _, _ := strings.Cut(ref, ":")
		if strings.HasPrefix(id, string(c.account.UID)+"-") {
			seen[music.ID(id)] = true
		}
	}
	count := strconv.Itoa(min(waveLimit, 20+len(seen)))
	w := music.Wave{Session: "subsonic-wave:" + string(c.account.UID), Batch: "random"}
	appendSongs := func(songs []song) {
		picked := make([]song, 0, min(15, len(songs)))
		for _, s := range songs {
			id := c.id(s.ID)
			if id == "" || seen[id] || s.IsVideo || s.IsDir {
				continue
			}
			picked = append(picked, s)
			seen[id] = true
			if len(picked) == 15 {
				break
			}
		}
		for _, track := range c.tracks(picked) {
			w.Sequence = append(w.Sequence, struct {
				Track music.Track `json:"track"`
			}{track})
		}
	}
	if entity != "" {
		// Navidrome accepts track and artist IDs. Use one playable track as
		// the seed for an album. Servers may not implement similar songs.
		if entity == "album" {
			r, err := c.getWindow(ctx, "getAlbum", url.Values{"id": {source}}, 0, music.PageSize)
			if err != nil {
				return music.Wave{}, err
			}
			source = ""
			for _, s := range r.Album.Song.items {
				if c.id(s.ID) != "" && !s.IsVideo && !s.IsDir {
					source = string(s.ID)
					break
				}
			}
			if source == "" {
				return music.Wave{}, errors.New("В альбоме Subsonic нет доступных треков")
			}
		}
		if entity != "artist" {
			seen[c.id(music.ID(source))] = true
		}
		r, err := c.get(ctx, "getSimilarSongs2", url.Values{"id": {source}, "count": {count}})
		if err != nil {
			return music.Wave{}, fmt.Errorf("Похожие треки Subsonic недоступны: %w", err)
		}
		appendSongs(r.SimilarSongs2.Song)
		w.Batch = "similar"
	} else {
		params.Set("size", count)
		// If a narrow genre is exhausted, try another selection without
		// starting a request for every genre in a large library.
		rand.Shuffle(len(selected), func(i, j int) { selected[i], selected[j] = selected[j], selected[i] })
		for i := 0; i < max(1, min(len(selected), 3)); i++ {
			if len(selected) > 0 {
				params.Set("genre", selected[i])
			}
			r, err := c.get(ctx, "getRandomSongs", params)
			if err != nil {
				return music.Wave{}, err
			}
			appendSongs(r.RandomSongs.Song)
			if len(w.Sequence) > 0 {
				break
			}
		}
	}
	if len(w.Sequence) == 0 {
		if entity != "" {
			return music.Wave{}, errors.New("Сервер Subsonic не вернул новых похожих треков")
		}
		return music.Wave{}, errors.New("На сервере Subsonic нет новых треков по выбранным условиям")
	}
	return w, nil
}
