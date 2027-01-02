package main

import (
	"context"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"yago/internal/music"
	"yago/internal/subsonic"
)

type serverPlaylistUI struct {
	form                   *playlistForm
	create, rename, delete widget.Clickable
	row                    int
	seq                    uint64
}

type playlistForm struct {
	client               *subsonic.Client
	sources              []*subsonic.Client
	kind, message        string
	playlist             music.Playlist
	track                music.Track
	row, page            int
	busy                 bool
	cancelRead           context.CancelFunc
	name                 widget.Editor
	back, submit, create widget.Clickable
	list                 widget.List
	playlists            []music.Playlist
	choices              []widget.Clickable
}

func (u *UI) editableServerPlaylist() *music.Playlist {
	p := u.disc.view.ServerPlaylist
	if p == nil || p.ReadOnly || u.busy || u.page != "tracks" || u.disc.view.Kind != "playlist" ||
		u.disc.view.ID != p.Kind || u.serverForID(p.Kind) == nil {
		return nil
	}
	return p
}

func (u *UI) playlistTrackEntries(t music.Track, row bool, index []int) []menuEntry {
	if u.serverForID(t.ID) == nil {
		return nil
	}
	entries := []menuEntry{{Label: "Добавить в плейлист на сервере…", Action: "server-list-add", ID: t.ID}}
	p := u.editableServerPlaylist()
	if p == nil || u.serverForID(t.ID) != u.serverForID(p.Kind) {
		return entries
	}
	// Repeated tracks require a particular row. Never guess which occurrence
	// to remove when the action comes from the player.
	selected := -1
	if row && len(index) > 0 {
		selected = index[0]
	} else {
		for i, song := range u.tracks {
			if song.ID == t.ID {
				if selected >= 0 {
					return entries
				}
				selected = i
			}
		}
	}
	if selected >= 0 && selected < len(u.tracks) && u.tracks[selected].ID == t.ID {
		u.disc.remote.row = selected
		entries = append(entries, menuEntry{Label: "Убрать из этого плейлиста…", Action: "server-list-remove", ID: t.ID, Group: string(p.Kind)})
	}
	return entries
}

func (u *UI) serverPlaylistAction(x menuEntry) bool {
	if x.Action != "server-list-add" && x.Action != "server-list-remove" {
		return false
	}
	t := u.shell.actionTrack
	client := u.serverForID(x.ID)
	u.closeMenu()
	if client == nil || t.ID != x.ID || u.disc.remote.form != nil {
		return true
	}
	f := &playlistForm{client: client, kind: "choose", track: t}
	if x.Action == "server-list-remove" {
		p, i := u.editableServerPlaylist(), u.disc.remote.row
		if p == nil || string(p.Kind) != x.Group || i < 0 || i >= len(u.tracks) || u.tracks[i].ID != t.ID {
			u.status = "Плейлист изменился. Откройте его заново"
			return true
		}
		f.kind, f.playlist, f.row, f.page = "remove", *p, i, u.disc.view.Page
	}
	u.openPlaylistForm(f)
	return true
}

func (u *UI) openPlaylistForm(f *playlistForm) {
	if u.disc.remote.form != nil || f.client == nil {
		return
	}
	u.disc.remote.form = f
	f.name = widget.Editor{SingleLine: true, Submit: true}
	f.list.Axis = layout.Vertical
	switch f.kind {
	case "rename":
		f.name.SetText(f.playlist.Title)
	case "create":
		if f.track.ID == "" && u.services.mode == "all" {
			if clients := u.serverClients(); len(clients) > 1 {
				f.sources = clients
				f.choices = make([]widget.Clickable, len(clients))
			}
		}
	case "choose":
		u.submitPlaylistAction()
	}
}

func (u *UI) closePlaylistForm() {
	f := u.disc.remote.form
	if f == nil || f.busy && f.cancelRead == nil {
		return
	}
	if f.cancelRead != nil {
		f.cancelRead()
	}
	u.disc.remote.form = nil
}

func (u *UI) updatePlaylistForm(gtx layout.Context) {
	f := u.disc.remote.form
	esc, _ := gtx.Event(key.Filter{Name: key.NameEscape})
	if f.back.Clicked(gtx) || esc != nil {
		u.closePlaylistForm()
		return
	}
	if f.busy {
		return
	}
	if f.kind == "choose" && f.create.Clicked(gtx) {
		f.kind, f.message, f.playlists, f.choices = "create", "", nil, nil
		return
	}
	for i := range f.choices {
		if !f.choices[i].Clicked(gtx) {
			continue
		}
		if len(f.sources) != 0 {
			f.client, f.sources, f.choices = f.sources[i], nil, nil
		} else {
			f.playlist, f.kind = f.playlists[i], "add"
			f.playlists, f.choices = nil, nil
			u.submitPlaylistAction()
		}
		return
	}
	if f.kind == "choose" || len(f.sources) != 0 {
		return
	}
	submit := f.submit.Clicked(gtx)
	if f.kind == "create" || f.kind == "rename" {
		for {
			e, ok := f.name.Update(gtx)
			if !ok {
				break
			}
			if _, ok := e.(widget.SubmitEvent); ok {
				submit = true
			}
		}
	}
	if submit {
		u.submitPlaylistAction()
	}
}

func (u *UI) submitPlaylistAction() {
	s := &u.disc.remote
	f := s.form
	if f == nil || f.busy || len(f.sources) != 0 {
		return
	}
	client, kind, p, track, row, page := f.client, f.kind, f.playlist, f.track.ID, f.row, f.page
	if u.serverForID(client.Identity().UID) != client {
		f.message = "Сервер отключён"
		return
	}
	name := strings.TrimSpace(f.name.Text())
	if (kind == "rename" || kind == "create") && name == "" {
		f.message = "Введите название"
		return
	}
	var ids []music.ID
	if kind == "remove" {
		current := u.editableServerPlaylist()
		if current == nil || *current != p || page != u.disc.view.Page || row < 0 || row >= len(u.tracks) || u.tracks[row].ID != track {
			f.message = "Плейлист изменился. Откройте его заново"
			return
		}
		ids = make([]music.ID, len(u.tracks))
		for i := range ids {
			ids[i] = u.tracks[i].ID
		}
	}
	ctx, cancel := context.WithTimeout(u.ctx, 25*time.Second)
	s.seq++
	e := event{kind: "server-playlist-action", featureID: s.seq, gen: u.gen}
	f.busy, f.message = true, "Сохраняем…"
	if kind == "choose" {
		f.cancelRead, f.message = cancel, "Загружаем плейлисты…"
	}
	// Avoid capturing UI state in the worker, including the current song and
	// selected server, both of which can change during a network request.
	go func() {
		defer cancel()
		switch kind {
		case "choose":
			e.playlists, e.err = client.Playlists(ctx, client.Identity().UID)
		case "create":
			e.err = client.CreatePlaylist(ctx, name, track)
			e.message = "Плейлист создан на сервере"
		case "add":
			e.err = client.AddPlaylistTrack(ctx, p, track)
			e.message = "Трек добавлен в плейлист"
		case "remove":
			e.err = client.RemovePlaylistTrackFromWindow(ctx, p, ids, row, page)
			e.message = "Трек убран из плейлиста"
		case "rename":
			e.err = client.RenamePlaylist(ctx, p, name)
			e.message = "Плейлист переименован"
		case "delete":
			e.err = client.DeletePlaylist(ctx, p)
			e.message = "Плейлист удалён с сервера"
		}
		u.emit(e)
	}()
}

func (u *UI) finishPlaylistAction(e event) {
	s := &u.disc.remote
	f := s.form
	if f == nil || !f.busy || e.featureID != s.seq {
		return
	}
	f.busy, f.cancelRead, f.message = false, nil, ""
	if e.gen != u.gen || u.serverForID(f.client.Identity().UID) != f.client {
		u.closePlaylistForm()
		return
	}
	if e.err != nil {
		f.message = e.err.Error()
		return
	}
	if f.kind == "choose" {
		for _, p := range e.playlists {
			if !p.ReadOnly {
				f.playlists = append(f.playlists, p)
			}
		}
		f.choices = make([]widget.Clickable, len(f.playlists))
		if len(f.playlists) == 0 {
			f.message = "Нет доступных для записи плейлистов"
		}
		return
	}
	u.closePlaylistForm()
	u.status = e.message
	// Reload visible rows only. A playlist may also be the playback queue:
	// neither a delete nor a refresh may mutate that backing array.
	p := f.playlist
	for i := range u.navigation {
		s := &u.navigation[i]
		if s.page == "playlists" || p.Kind != "" && s.view.ID == p.Kind && s.view.Kind == "playlist" {
			s.refreshPlaylists = true
		}
	}
	if u.busy {
		return
	}
	wasNavigating := u.backNavigating
	u.backNavigating = true
	defer func() { u.backNavigating = wasNavigating }()
	if u.page == "playlists" {
		u.load("playlists")
	} else if v := u.disc.view; v.Kind == "playlist" && v.ID == p.Kind && u.page == "tracks" {
		if f.kind == "delete" {
			u.load("playlists")
		} else {
			if f.kind == "remove" && v.Page > 0 && p.TrackCount-1 <= v.Page*subsonic.PlaylistWindowSize {
				v.Page--
			}
			u.loadPlaylistWindow(p, v.Page, v.FromSearch)
		}
	}
}
