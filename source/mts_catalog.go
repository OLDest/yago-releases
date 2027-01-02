package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/store"
)

// MTS owns its credentials even when another provider is the primary profile.
type mtsState struct {
	panel       *mtsPanel
	restoring   *mtsPanel
	selection   mtsPage
	client      mtsSession
	account     music.Account
	sessionOnly bool
}

func (u *UI) mtsAPI() *music.API {
	if c, ok := u.mts.client.(*mts.Client); ok && mts.ValidID(u.mts.account.UID) {
		return &music.API{Backend: c}
	}
	return nil
}

type mtsSession interface {
	trackStreamer
	SearchPage(context.Context, string, string, int) (music.SearchPage, error)
	LikesPage(context.Context, music.ID, int) ([]music.Track, bool, error)
	Playlists(context.Context, music.ID) ([]music.Playlist, error)
	Playlist(context.Context, music.ID, music.ID) ([]music.Track, error)
	Close()
}

type mtsPanel struct {
	field                                               widget.Editor
	close, submit, likes, playlists, logout, next, prev widget.Clickable
	browser, paste, reveal                              widget.Clickable
	hideAt                                              time.Time
	pasting                                             bool
	login                                               mtsSignIn
	interactive                                         bool
	list                                                layout.List
	rows                                                []widget.Clickable
	stop                                                context.CancelFunc
	message                                             string
	saved                                               bool
	loggingOut                                          bool
	data                                                mtsPage
}

type mtsPage struct {
	action, query string
	page          int
	more          bool
	tracks        []music.Track
	playlists     []music.Playlist
}

type mtsResult struct {
	panel   *mtsPanel
	page    mtsPage
	grant   string
	client  *mts.Client
	account music.Account
	saved   bool
	err     error
}

// Drop the editor (including its undo history) before leaving sign-in.
func (p *mtsPanel) clearToken() {
	p.pasting = false
	p.hideAt = time.Time{}
	p.field = widget.Editor{SingleLine: true, Submit: true, Mask: '•', InputHint: key.HintPassword}
}

func (u *UI) openMTS() {
	if u.mts.restoring != nil {
		u.mts.panel, u.mts.restoring = u.mts.restoring, nil
		u.mts.panel.interactive = true
		return
	}
	u.showMTS(newMTSSignIn(), true)
}

func (u *UI) showMTS(login mtsSignIn, interactive bool) {
	p := &mtsPanel{login: login, interactive: interactive, field: widget.Editor{SingleLine: true, Submit: true}, list: layout.List{Axis: layout.Vertical}}
	u.mts.panel = p
	if u.mts.client == nil {
		p.clearToken()
		u.loadMTS("restore", 0, music.Playlist{})
	} else {
		p.saved = !u.mts.sessionOnly
		if isMTSList(u.queue) {
			p.data = u.mts.selection
			p.data.tracks = u.queue
			p.rows = make([]widget.Clickable, len(u.queue))
			p.field.SetText(p.data.query)
		}
	}
}

func (u *UI) closeMTS() {
	p := u.mts.panel
	if p == nil || p.loggingOut {
		return
	}
	if p.stop != nil {
		p.stop()
	}
	if u.mts.client == nil {
		p.clearToken()
	}
	u.mts.panel = nil
}

// Each panel owns at most one request. A reply for a dismissed panel is ignored.
func (u *UI) loadMTS(action string, page int, playlist music.Playlist) {
	p := u.mts.panel
	if p == nil || p.stop != nil || page < 0 {
		return
	}
	if u.mts.client == nil && action != "login" && action != "restore" && action != "logout" && action != "browser" {
		return
	}
	if action == "browser" && (!p.interactive || u.mts.client != nil || p.login.authorize == nil || p.field.ReadOnly) {
		return
	}
	p.pasting = false
	var input string
	if action == "search-page" {
		action, input = "search", p.data.query
	} else if action == "login" || action == "search" {
		input = strings.TrimSpace(p.field.Text())
		if input == "" {
			p.message = "Введите запрос"
			if action == "login" {
				p.message = "Введите токен МТС Музыки"
			}
			return
		}
	}
	if u.mts.client == nil && action != "restore" {
		p.clearToken()
	}
	client, owner, saved := u.mts.client, u.mts.account.UID, p.saved
	timeout, message := 25*time.Second, "Загрузка…"
	if action == "browser" {
		timeout, message = 10*time.Minute+25*time.Second, "Войдите в аккаунт МТС в открывшемся окне"
	}
	ctx, cancel := context.WithTimeout(u.ctx, timeout)
	p.loggingOut = action == "logout"
	p.stop, p.message = cancel, message
	k := credentialKey(u.device, "mts")
	login := p.login
	go func() {
		defer cancel()
		r := &mtsResult{panel: p, page: mtsPage{action: action, page: page}, saved: saved}
		switch action {
		case "restore", "login", "browser":
			login.run(ctx, k, input, r)
		case "logout":
			if saved && store.Delete(k) != nil {
				r.err = errors.New("Не удалось удалить сохранённый вход")
			}
		case "search":
			res, err := client.SearchPage(ctx, input, "track", page)
			r.page.query, r.page.tracks, r.page.more, r.err = input, res.Tracks, res.More, err
		case "likes":
			r.page.tracks, r.page.more, r.err = client.LikesPage(ctx, owner, page)
		case "playlists":
			r.page.playlists, r.err = client.Playlists(ctx, owner)
		case "playlist":
			r.page.tracks, r.err = client.Playlist(ctx, playlist.Owner.UID, playlist.Kind)
		}
		if ctx.Err() != nil && action != "logout" {
			r.err = ctx.Err()
		}
		u.emit(event{mts: r})
	}()
}

func (u *UI) finishMTS(r *mtsResult) {
	grant := r.grant
	r.grant = ""
	p := u.mts.panel
	if r.panel != nil && r.panel == u.mts.restoring {
		p, u.mts.restoring = u.mts.restoring, nil
		if (r.err != nil || r.client == nil) && u.pendingPlayback != nil && music.IsMTS(u.pendingPlayback.Owner) {
			u.status = "Для продолжения откройте «Профиль → Аккаунты → МТС Музыка»"
		}
	}
	if r.client != nil && (r.err != nil || p != r.panel) {
		r.client.Close()
	}
	if p == nil || p != r.panel {
		return
	}
	if !p.interactive {
		defer func() {
			if u.disc.menu == "profile-accounts" {
				u.openAccountsMenu()
			}
		}()
	}
	p.stop, p.message, p.loggingOut = nil, "", false
	p.saved = r.saved
	if r.err != nil {
		if !p.interactive && u.services.mode == "mts" {
			u.status = r.err.Error()
		}
		p.message = r.err.Error()
		if errors.Is(r.err, context.DeadlineExceeded) {
			p.message = "МТС Музыка не ответила вовремя"
			if r.page.action == "browser" {
				p.message = "Время входа истекло. Попробуйте ещё раз."
			}
		}
		return
	}
	switch r.page.action {
	case "browser":
		if !p.interactive || grant == "" || u.mts.client != nil {
			return
		}
		p.field.SetText(grant)
		p.field.ReadOnly = true
		p.message = "Токен получен. Нажмите «Применить», чтобы подключить аккаунт."
	case "restore", "login":
		if r.client != nil {
			u.mts.client, u.mts.account, u.mts.sessionOnly = r.client, r.account, !r.saved
			if u.services.enabled && (u.services.mode == "mts" || u.services.mode == "all") {
				u.bindServiceMode()
				u.initPreferences()
				autoRefreshLibrary()
				if u.services.restoring == 0 {
					u.restorePlayback()
				}
			}
			p.field = widget.Editor{SingleLine: true, Submit: true}
			p.list.Position = layout.Position{}
			if u.pendingPlayback != nil && music.IsMTS(u.pendingPlayback.Owner) {
				u.restorePlayback()
			}
		}
	case "logout":
		u.detachMTS()
		if u.mts.client != nil {
			u.mts.client.Close()
		}
		u.mts = mtsState{}
		if u.services.enabled && (u.services.mode == "mts" || u.services.mode == "all") {
			if u.services.mode == "mts" {
				u.services.mode = "all"
				_ = os.WriteFile(filepath.Join(stateDir, "service-mode"), []byte("all"), 0600)
			}
			u.applyServiceMode(true)
		}
		u.status = "МТС Музыка отключена"
	default:
		p.data = r.page
		p.list.Position = layout.Position{}
		p.rows = make([]widget.Clickable, len(p.data.tracks)+len(p.data.playlists))
		if len(p.rows) == 0 {
			p.message = "Список пуст"
		}
	}
}
