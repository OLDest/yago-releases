//go:build windows || android

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yago/internal/mobile"
	"yago/internal/music"
)

type autoTarget struct {
	Kind  string   `json:"k"`
	Owner music.ID `json:"o,omitempty"`
	ID    music.ID `json:"i,omitempty"`
	Track music.ID `json:"t,omitempty"`
}
type autoItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist,omitempty"`
	Playable bool   `json:"playable"`
}

func autoID(t autoTarget) string {
	b, _ := json.Marshal(t)
	return base64.RawURLEncoding.EncodeToString(b)
}
func autoDecode(id string) (autoTarget, error) {
	var t autoTarget
	b, e := base64.RawURLEncoding.DecodeString(id)
	if e == nil {
		e = json.Unmarshal(b, &t)
	}
	if e == nil && t.Kind != "likes" && t.Kind != "playlist" && t.Kind != "playlists" && t.Kind != "wave" {
		e = errors.New("Unknown car media ID")
	}
	return t, e
}
func autoReply(request string, items []autoItem, err error) {
	v := struct {
		Request string     `json:"request"`
		Items   []autoItem `json:"items"`
		Error   string     `json:"error,omitempty"`
	}{Request: request, Items: items}
	if err != nil {
		v.Error = "Не удалось загрузить музыку. Проверьте подключение и вход на телефоне."
	}
	b, _ := json.Marshal(v)
	_, _ = mobile.Call("autoResult", string(b))
}

// Called only by the controller, under the UI lock. Network requests never hold it.
func (u *UI) autoCommand(command string) bool {
	if !strings.HasPrefix(command, "auto:") {
		return false
	}
	var req struct {
		Request string `json:"request"`
		ID      string `json:"id"`
		Play    bool   `json:"play"`
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(command, "auto:")), &req) != nil {
		return true
	}
	t, err := autoDecode(req.ID)
	if err != nil {
		autoReply(req.Request, nil, err)
		return true
	}
	if req.Play && t.Kind == "wave" {
		u.autoSequence++
		if u.api == nil {
			autoReply(req.Request, nil, errors.New("Sign in required"))
			return true
		}
		if u.isWave && len(u.queue) > 0 {
			u.resumePlayback()
			autoReply(req.Request, nil, nil)
		} else {
			u.autoWaveRequest = req.Request
			u.loadWave(true)
		}
		return true
	}
	api, uid := u.playlistLibraryAPI(), u.account.UID
	if t.Kind == "likes" {
		api = u.api
	}
	if t.Owner != "" {
		uid = t.Owner
	}
	if api == nil {
		autoReply(req.Request, nil, errors.New("Sign in required"))
		return true
	}
	sequence := u.autoSequence
	if req.Play {
		u.autoSequence++
		sequence = u.autoSequence
	}
	mode, owner, auth, generation, playID := u.services.mode, u.account.UID, u.services.authID, u.gen, u.playID
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, 20*time.Second)
		defer cancel()
		var tracks []music.Track
		var items []autoItem
		var e error
		switch t.Kind {
		case "playlists":
			var lists []music.Playlist
			lists, e = api.Playlists(ctx, uid)
			for _, p := range lists {
				items = append(items, autoItem{ID: autoID(autoTarget{Kind: "playlist", Owner: p.Owner.UID, ID: p.Kind}), Title: p.Title})
			}
		case "likes":
			tracks, e = api.Likes(ctx, uid)
		case "playlist":
			tracks, e = api.Playlist(ctx, uid, t.ID)
		default:
			e = errors.New("Unsupported media selection")
		}
		if music.IsPartialLibrary(e) && (len(tracks) > 0 || len(items) > 0) {
			e = nil
		}
		if !req.Play {
			if len(tracks) > 0 {
				all := t
				all.Track = ""
				items = append(items, autoItem{ID: autoID(all), Title: "Воспроизвести всё", Playable: true})
			}
			for _, track := range tracks {
				if track.Available != nil && !*track.Available {
					continue
				}
				target := t
				target.Track = track.ID
				items = append(items, autoItem{ID: autoID(target), Title: track.Title, Artist: track.Artist(), Playable: true})
			}
		}
		select {
		case u.up.events <- func() {
			if mode != u.services.mode || owner != u.account.UID || auth != u.services.authID {
				autoReply(req.Request, nil, errors.New("Account changed"))
				return
			}
			if !req.Play {
				autoReply(req.Request, items, e)
				return
			}
			if sequence != u.autoSequence || generation != u.gen || playID != u.playID {
				autoReply(req.Request, nil, nil)
				return
			}
			if e != nil || len(tracks) == 0 {
				autoReply(req.Request, nil, errors.New("No tracks"))
				return
			}
			index := 0
			if t.Track != "" {
				index = -1
				for i, track := range tracks {
					if track.ID == t.Track {
						index = i
						break
					}
				}
				if index < 0 {
					autoReply(req.Request, nil, errors.New("Track removed"))
					return
				}
			}
			u.feedback("skip")
			u.cancelLibrary()
			u.gen++
			u.cancelWaveContinuation()
			u.queue = append([]music.Track(nil), tracks...)
			u.queueOffline = false
			u.offlineQueuePlaylist = ""
			u.isWave = false
			u.resetOrder(index)
			u.start(index)
			autoReply(req.Request, nil, nil)
		}:
		case <-u.ctx.Done():
		}
	}()
	return true
}
