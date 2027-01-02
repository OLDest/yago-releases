//go:build windows || android

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"yago/internal/mobile"
	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/subsonic"
)

const autoMaxID = 3000 // Reserve space for the JSON envelope in the 4096-byte JNI command.

type autoTarget struct {
	Kind   string   `json:"k"`
	Owner  music.ID `json:"o,omitempty"`
	ID     music.ID `json:"i,omitempty"`
	Track  music.ID `json:"t,omitempty"`
	Page   int      `json:"p,omitempty"`
	Offset int      `json:"s,omitempty"`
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
	if id == "root" {
		return autoTarget{Kind: "root"}, nil
	}
	if len(id) > autoMaxID {
		return t, errors.New("Invalid car media ID")
	}
	b, e := base64.RawURLEncoding.DecodeString(id)
	if e == nil {
		e = json.Unmarshal(b, &t)
	}
	if e != nil || t.Page < 0 || t.Page > 1000 || t.Offset < 0 || t.Offset > 100000 || t.Offset%music.PageSize != 0 ||
		music.IsMTS(t.Owner) && !mts.ValidID(t.Owner) || music.IsMTS(t.ID) && !mts.ValidID(t.ID) || music.IsMTS(t.Track) && !mts.ValidID(t.Track) {
		return t, errors.New("Invalid car media ID")
	}
	switch t.Kind {
	case "likes", "playlists", "wave", "radio", "server", "albums", "artists":
		if t.ID != "" || t.Owner != "" {
			return t, errors.New("Unexpected car media owner")
		}
	case "album", "artist":
		if !music.IsSubsonic(t.ID) || t.Owner != "" {
			return t, errors.New("Invalid server object")
		}
	case "playlist":
		if music.IsMTS(t.Owner) != music.IsMTS(t.ID) || t.Track != "" && music.IsMTS(t.Track) != music.IsMTS(t.ID) || t.ID == "" || (music.IsSubsonic(t.Owner) && !music.IsSubsonic(t.ID)) {
			return t, errors.New("Invalid playlist")
		}
	default:
		return t, errors.New("Unknown car media ID")
	}
	return t, nil
}

// Rebuild the car tabs after cold-start profile restoration or a source switch.
func autoRefreshLibrary() { autoReply("refresh", nil, nil) }

// AAOS accepts at most four browsable root tabs. Keep play actions one level down.
func (u *UI) autoRoot() []autoItem {
	items := []autoItem{
		{ID: autoID(autoTarget{Kind: "radio"}), Title: u.waveLabel()},
		{ID: autoID(autoTarget{Kind: "likes"}), Title: "Избранное"},
		{ID: autoID(autoTarget{Kind: "playlists"}), Title: "Плейлисты"},
	}
	if u.serverVisible() {
		items = append(items, autoItem{ID: autoID(autoTarget{Kind: "server"}), Title: "Navidrome"})
	}
	return items
}

// Captured under the UI lock. A previously browsed server ID must not grant
// access after the phone switches to another profile.
type autoCatalog struct {
	api    *music.API
	uid    music.ID
	server *subsonic.Client
}

func (u *UI) autoCatalog(t autoTarget) autoCatalog {
	c := autoCatalog{api: u.api, uid: u.account.UID}
	switch t.Kind {
	case "server", "albums", "artists", "album", "artist":
		c.api = u.visibleServerAPI()
	case "playlists", "playlist":
		c.api = u.playlistLibraryAPI()
		if t.Owner != "" {
			c.uid = t.Owner
		}
	}
	if music.IsSubsonic(t.ID) {
		c.server = u.serverForID(t.ID)
		if c.server == nil || !u.serverVisible() || u.services.mode != "all" && u.activeServer() != c.server ||
			t.Owner != "" && t.Owner != c.server.Identity().UID {
			return autoCatalog{}
		}
	}
	return c
}

// Mixed sources can contribute multiple native pages at once. Offset walks
// that merged batch before Page requests the next batch from the providers.
func autoWindow[T any](rows []T, t autoTarget, more bool) ([]T, autoTarget) {
	start := min(t.Offset, len(rows))
	end := min(start+music.PageSize, len(rows))
	next := t
	next.Track = ""
	switch {
	case end < len(rows) && end <= 100000:
		next.Offset = end
	case more && t.Page < 1000:
		next.Page++
		next.Offset = 0
	default:
		next = autoTarget{}
	}
	return rows[start:end], next
}

// Keep large tags out of JNI and Binder. The phone retains the original names.
func autoText(s string) string {
	count := 0
	for i := range s {
		if count == 120 {
			return s[:i] + "…"
		}
		count++
	}
	return s
}

func (c autoCatalog) load(ctx context.Context, t autoTarget, play bool) ([]autoItem, []music.Track, error) {
	var items []autoItem
	var tracks []music.Track
	var next autoTarget
	var more bool
	var err error
	if play && t.Kind != "likes" && t.Kind != "playlist" && t.Kind != "album" && t.Kind != "artist" {
		return nil, nil, errors.New("Not a playable item")
	}
	switch t.Kind {
	case "server":
		items = []autoItem{
			{ID: autoID(autoTarget{Kind: "albums"}), Title: "Альбомы"},
			{ID: autoID(autoTarget{Kind: "artists"}), Title: "Исполнители"},
		}
	case "albums", "artists":
		var result music.SearchPage
		result, err = serverLibraryPage(ctx, c.api, strings.TrimSuffix(t.Kind, "s"), t.Page)
		if t.Kind == "albums" {
			result.Albums, next = autoWindow(result.Albums, t, result.More)
			for _, album := range result.Albums {
				items = append(items, autoItem{ID: autoID(autoTarget{Kind: "album", ID: album.ID}), Title: autoText(album.Title)})
			}
		} else {
			result.Artists, next = autoWindow(result.Artists, t, result.More)
			for _, artist := range result.Artists {
				items = append(items, autoItem{ID: autoID(autoTarget{Kind: "artist", ID: artist.ID}), Title: autoText(artist.Name)})
			}
		}
	case "playlists":
		var lists []music.Playlist
		lists, err = c.api.Playlists(ctx, c.uid)
		lists, next = autoWindow(lists, t, false)
		for _, p := range lists {
			id := autoID(autoTarget{Kind: "playlist", Owner: p.Owner.UID, ID: p.Kind})
			if len(id) <= autoMaxID {
				items = append(items, autoItem{ID: id, Title: autoText(p.Title)})
			}
		}
	case "likes":
		tracks, more, err = c.api.LikesPage(ctx, c.uid, t.Page)
	case "playlist":
		if c.server != nil {
			tracks, more, err = c.server.PlaylistPage(ctx, t.ID, t.Page)
		} else {
			tracks, err = c.api.Playlist(ctx, c.uid, t.ID)
		}
	case "album":
		tracks, more, err = c.server.AlbumPage(ctx, t.ID, t.Page)
	case "artist":
		tracks, more, err = c.server.ArtistTracks(ctx, t.ID, t.Page)
	default:
		return nil, nil, errors.New("Unsupported media selection")
	}
	if len(tracks) > 0 || more {
		rows, following := autoWindow(tracks, t, more)
		next = following
		tracks = make([]music.Track, 0, len(rows))
		for _, track := range rows {
			if track.ID == "" || track.Available != nil && !*track.Available {
				continue
			}
			tracks = append(tracks, track)
		}
		if play {
			return nil, tracks, err
		}
		if len(tracks) > 0 {
			title := "Воспроизвести всё"
			if t.Page != 0 || t.Offset != 0 || next.Kind != "" {
				title = "Воспроизвести страницу"
			}
			t.Track = ""
			items = append(items, autoItem{ID: autoID(t), Title: title, Playable: true})
		}
		for _, track := range tracks {
			t.Track = track.ID
			if id := autoID(t); len(id) <= autoMaxID {
				items = append(items, autoItem{ID: id, Title: autoText(track.Title), Artist: autoText(track.Artist()), Playable: true})
			}
		}
	}
	if next.Kind != "" {
		items = append(items, autoItem{ID: autoID(next), Title: "Далее"})
	}
	return items, nil, err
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
	if !req.Play && t.Kind == "root" {
		autoReply(req.Request, u.autoRoot(), nil)
		return true
	}
	if !req.Play && t.Kind == "radio" {
		autoReply(req.Request, []autoItem{{ID: autoID(autoTarget{Kind: "wave"}), Title: u.waveLabel(), Playable: true}}, nil)
		return true
	}
	if req.Play && u.autoWaveRequest != "" {
		u.cancelLibrary()
		autoReply(u.autoWaveRequest, nil, nil)
		u.autoWaveRequest = ""
	}
	if req.Play && t.Kind == "wave" {
		u.autoSequence++
		if u.waveAPI() == nil {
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
	catalog := u.autoCatalog(t)
	if catalog.api == nil {
		autoReply(req.Request, nil, errors.New("Sign in required"))
		return true
	}
	sequence := u.autoSequence
	if req.Play {
		u.autoSequence++
		sequence = u.autoSequence
	}
	mode, owner, auth, generation, playID := u.services.mode, u.account.UID, u.services.authID, u.gen, u.playID
	active, controller, events := u.api, u.ctx, u.up.events
	go func() {
		ctx, cancel := context.WithTimeout(controller, 20*time.Second)
		defer cancel()
		items, tracks, e := catalog.load(ctx, t, req.Play)
		if music.IsPartialLibrary(e) && (len(tracks) > 0 || len(items) > 0) {
			e = nil
		}
		select {
		case events <- func() {
			if mode != u.services.mode || owner != u.account.UID || auth != u.services.authID || active != u.api {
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
			tracks = slices.DeleteFunc(tracks, u.blocked)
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
			u.queue = tracks
			u.queueOffline = false
			u.offlineQueuePlaylist = ""
			u.isWave = false
			u.resetOrder(index)
			u.start(index)
			autoReply(req.Request, nil, nil)
		}:
		case <-controller.Done():
		}
	}()
	return true
}
