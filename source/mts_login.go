package main

import (
	"context"
	"errors"
	"strings"

	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/store"
)

// The login window is offered only where an isolated session can be opened.
type mtsSignIn struct {
	open      func(string) error
	authorize func(context.Context, func(string) error) (string, error)
	check     func(*mts.Client, context.Context) (music.Account, error)
	load      func(string) (music.Token, error)
	save      func(string, music.Token) error
}

func newMTSSignIn() mtsSignIn {
	login := mtsSignIn{open: openBrowser, check: (*mts.Client).Account, load: store.Load, save: store.Save}
	if mts.SessionReady() {
		// The window opens the MTS Music site itself; the token is taken
		// from that page's session, like the Zvuk login.
		login.authorize = func(ctx context.Context, _ func(string) error) (string, error) {
			return mts.SessionLogin(ctx)
		}
	}
	return login
}

func checkMTSInput(token string) error {
	if strings.Trim(token, " +()-0123456789") == "" {
		return errors.New("Введите ya_token. Номер и код из СМС нужны только на сайте МТС.")
	}
	if !mts.ValidTokenText(token) || strings.ContainsAny(token, ":;\"{}") || strings.HasPrefix(token, "ya_token=") {
		return errors.New("Вставьте только значение ya_token")
	}
	return nil
}

// Validate new credentials against the music account before replacing a
// saved login. Never forward a general identity token or an SMS code.
func (login mtsSignIn) run(ctx context.Context, key, input string, r *mtsResult) {
	switch r.page.action {
	case "restore":
		t, err := login.load(key)
		if errors.Is(err, store.ErrNoCredential) {
			return
		}
		if err != nil || t.Service != "mts" || t.Access == "" {
			r.err = errors.New("Не удалось прочитать сохранённый вход в МТС Музыку")
			return
		}
		r.saved, input = true, t.Access
	case "browser":
		// A provider callback is an offer, not consent to use or store it.
		grant, err := login.authorize(ctx, login.open)
		switch {
		case ctx.Err() != nil:
			r.err = ctx.Err()
		case err != nil:
			r.err = err
		case checkMTSInput(grant) != nil:
			r.err = errors.New("МТС не предоставила доступ к музыке")
		default:
			r.grant = grant
		}
		return
	case "login":
		if r.err = checkMTSInput(input); r.err != nil {
			return
		}
	}
	if ctx.Err() != nil {
		r.err = ctx.Err()
		return
	}
	if input == "" {
		r.err = errors.New("МТС не предоставила доступ к музыке")
		return
	}
	r.client = mts.New(input)
	r.account, r.err = login.check(r.client, ctx)
	if r.err != nil || ctx.Err() != nil || r.page.action == "restore" {
		return
	}
	if !mts.ValidID(r.account.UID) {
		r.err = errors.New("Не удалось подтвердить профиль МТС Музыки")
		return
	}
	if login.save(key, music.Token{Service: "mts", Access: input}) == nil {
		r.saved = true
	} else if r.saved {
		r.err = errors.New("Не удалось заменить прежний вход. Нажмите «Выйти» и подключите аккаунт заново.")
	}
}
