package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"yago/internal/music"
)

func TestYandexRestoreRefreshOnlyOnUnauthorized(t *testing.T) {
	old := music.Token{Service: "yandex", Access: "old", Refresh: "refresh"}
	offline := errors.New("offline")
	refresh := func(context.Context, string) (music.Token, error) { return music.Token{Access: "new"}, nil }
	check := func(context.Context, string) (music.Account, error) { return music.Account{}, offline }
	got, _, err := verifyYandex(t.Context(), old, check, refresh)
	if got != old || err != offline {
		t.Fatal("network error changed the token")
	}
	expired := func(ctx context.Context, s string) (music.Account, error) {
		if s == "old" {
			return music.Account{}, music.ErrYandexUnauthorized
		}
		return check(ctx, s)
	}
	got, _, err = verifyYandex(t.Context(), old, expired, refresh)
	if err != offline || got.Access != "new" || got.Refresh != "refresh" {
		t.Fatal("lost rotated token")
	}
	check = func(context.Context, string) (music.Account, error) { return music.Account{UID: "42"}, nil }
	got, _, err = verifyYandex(t.Context(), old, expired, refresh)
	if err != nil || got.Profile == nil || got.Profile.UID != "42" {
		t.Fatal("missing cached profile")
	}
}

func TestYandexColdStart(t *testing.T) {
	for _, mode := range []string{"yandex", "all"} {
		for _, cached := range []bool{true, false} {
			u := serviceTestUI(t)
			u.services.mode = mode
			u.services.yandex = nil
			u.services.yandexAccount = music.Account{}
			u.services.restoring = 2
			r := &u.services.yandexRetry
			t.Cleanup(r.stop)
			account := music.Account{UID: "11"}
			token := music.Token{Service: "yandex", Access: "saved"}
			if cached {
				token.Profile = &account
			}
			u.serviceEvent(event{kind: "service-restored", token: token, err: errors.New("offline")})
			u.serviceEvent(event{kind: "service-restored-empty"})
			if !r.pending || r.delay != 5*time.Second || (u.services.yandex != nil) != cached || u.status != r.message {
				t.Fatal("incorrect offline state", mode, cached)
			}
			u.queueOffline = true
			u.current = music.Track{ID: "local-track"}
			u.page = "tracks"
			u.serviceEvent(event{kind: "yandex-checked", featureID: r.id, token: token, account: account})
			if r.pending || u.api == nil || u.services.yandexAccount.UID != "11" || !u.queueOffline || u.current.ID != "local-track" || u.page != "tracks" {
				t.Fatal("recovery disrupted playback", mode, cached)
			}
		}
	}
}

func TestYandexRetryRejectedOrCancelled(t *testing.T) {
	u := serviceTestUI(t)
	r := &u.services.yandexRetry
	defer r.stop()
	token := music.Token{Service: "yandex", Access: "saved"}
	u.finishYandexCheck(event{token: token, err: errors.New("timeout")})
	id := r.id
	u.serviceEvent(event{kind: "yandex-checked", featureID: id, token: token, err: music.ErrYandexUnauthorized})
	if r.pending || u.api != nil || u.services.yandex != nil {
		t.Fatal("rejected token still active")
	}
	u.serviceEvent(event{kind: "yandex-checked", featureID: id, token: token, account: music.Account{UID: "11"}})
	if u.services.yandex != nil {
		t.Fatal("stale retry restored account")
	}
}
