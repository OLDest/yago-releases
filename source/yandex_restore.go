package main

import (
	"context"
	"errors"
	"time"

	"yago/internal/music"
	"yago/internal/store"
)

type profileRetry struct {
	id      uint64
	timer   *time.Timer
	delay   time.Duration
	pending bool
	message string
}

func (r *profileRetry) stop() {
	if r.timer != nil {
		r.timer.Stop()
	}
	*r = profileRetry{id: r.id + 1}
}

func (u *UI) yandexSelected() bool {
	return u.services.mode == "yandex" || u.services.mode == "all"
}

// Only an explicit rejection of the access token warrants exchanging a refresh token.
func verifyYandex(ctx context.Context, t music.Token, account func(context.Context, string) (music.Account, error), refresh func(context.Context, string) (music.Token, error)) (music.Token, music.Account, error) {
	a, err := account(ctx, t.Access)
	if errors.Is(err, music.ErrYandexUnauthorized) && t.Refresh != "" {
		fresh, e := refresh(ctx, t.Refresh)
		if e != nil {
			return t, music.Account{}, e
		}
		if fresh.Refresh == "" {
			fresh.Refresh = t.Refresh
		}
		fresh.Service, fresh.Profile = "yandex", t.Profile
		t = fresh
		a, err = account(ctx, t.Access)
	}
	if err == nil && a.UID == "" {
		err = errors.New("Яндекс не вернул профиль")
	}
	if err == nil {
		t.Profile = &a
	}
	return t, a, err
}

func (u *UI) startYandexCheck(kind string, id uint64, t music.Token) {
	device := u.device
	go func() {
		e := event{kind: kind, featureID: id}
		if t.Access == "" {
			var err error
			t, err = store.Load(device)
			if errors.Is(err, store.ErrNoCredential) {
				if kind == "service-restored" {
					e.kind = "service-restored-empty"
				}
				u.emit(e)
				return
			}
			if err != nil || t.Access == "" {
				e.token.Service = "yandex"
				e.err = errors.New("не удалось прочитать профиль Яндекса")
				u.emit(e)
				return
			}
		}
		t.Service = "yandex"
		ctx, cancel := context.WithTimeout(u.ctx, 30*time.Second)
		defer cancel()
		e.token, e.account, e.err = verifyYandex(ctx, t, func(ctx context.Context, access string) (music.Account, error) {
			api := music.New(access)
			defer api.HTTP.CloseIdleConnections()
			return api.Account(ctx)
		}, music.Refresh)
		if e.token.Access != t.Access || e.token.Refresh != t.Refresh || (e.err == nil && (t.Profile == nil || *t.Profile != e.account)) {
			e.message = "save-profile"
		}
		u.emit(e)
	}()
}

func (u *UI) finishYandexCheck(e event) {
	r := &u.services.yandexRetry
	if e.token.Service == "" || errors.Is(e.err, music.ErrYandexUnauthorized) {
		r.stop()
		u.services.yandex, u.services.yandexAccount = nil, music.Account{}
		if e.err != nil {
			r.message = e.err.Error()
		}
		return
	}
	if e.err == nil {
		r.stop()
		u.registerService(e)
	} else {
		if p := e.token.Profile; p != nil && p.UID != "" && e.token.Access != "" && u.services.yandex == nil {
			e.account = *p
			u.registerService(e)
		}
		r.pending = true
		r.message = "Профиль Яндекса не проверен. Повторим автоматически."
		r.delay = min(max(5*time.Second, 2*r.delay), 2*time.Minute)
		id, token := r.id, e.token
		r.timer = time.AfterFunc(r.delay, func() { u.emit(event{kind: "yandex-retry", featureID: id, token: token}) })
	}
	// A refresh can rotate the token even if the next account request times out.
	if e.message == "save-profile" {
		if err := store.Save(u.device, e.token); err != nil {
			r.message = "Не удалось сохранить профиль Яндекса на устройстве"
		}
	}
}

func (u *UI) handleYandexRetry(e event) {
	r := &u.services.yandexRetry
	if !r.pending || e.featureID != r.id {
		return
	}
	if e.kind == "yandex-retry" {
		u.startYandexCheck("yandex-checked", r.id, e.token)
		return
	}
	previous := r.message
	u.finishYandexCheck(e)
	if !u.yandexSelected() || r.pending || u.services.restoring > 0 {
		return
	}
	owner := u.account.UID
	u.bindServiceMode()
	if owner != u.account.UID {
		u.initPreferences()
	}
	if r.message != "" {
		u.status = r.message
	} else if u.status == previous {
		u.status = "Профиль Яндекса восстановлен"
	}
	if e.err == nil && !u.queueOffline && u.current.ID == "" {
		u.restorePlayback()
	}
}
