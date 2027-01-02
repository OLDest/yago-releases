package main

import (
	"context"
	"errors"

	"yago/internal/music"
)

func (u *UI) serverOnly() bool {
	s := &u.services
	if s.mode != "all" {
		return s.mode == "subsonic"
	}
	return s.subsonic != nil && s.yandex == nil && s.zvuk == nil &&
		(s.musify == nil || !s.musify.Client.SignedIn())
}

func (u *UI) serverVisible() bool {
	return u.services.subsonic != nil && (u.services.mode == "subsonic" || u.services.mode == "all")
}

func (u *UI) showServerLibrary() {
	if u.services.subsonic == nil {
		u.serviceAction("login-subsonic")
		return
	}
	u.shell.tab = "library"
	u.libraryMenu()
}

func serverLibraryPage(ctx context.Context, server *music.API, kind string, page int) (music.SearchPage, error) {
	client, ok := server.Backend.(interface {
		LibraryPage(context.Context, string, int) (music.SearchPage, error)
	})
	if !ok {
		return music.SearchPage{}, errors.New("Подключите сервер в профиле")
	}
	return client.LibraryPage(ctx, kind, page)
}
