package mts

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"yago/internal/mobile"
)

// SessionReady reports whether an isolated login window can be opened here.
func SessionReady() bool { return true }

// SessionLogin hands the sign-in to a private WebView process, exactly like
// the Zvuk login. The activity polls the MTS Music page and broadcasts the
// ya_token from its own session; the temporary process exits afterwards.
func SessionLogin(parent context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	id, e := mobile.Call("mtsAuthStart", sessionLoginURL)
	if e != nil || id == "" {
		return "", errors.New("Не удалось открыть вход в МТС Музыку")
	}
	defer mobile.Call("mtsAuthCancel", id)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", sessionCanceled(ctx)
		case <-tick.C:
			raw, e := mobile.Call("mtsAuthPoll", id)
			if e != nil {
				return "", e
			}
			if raw == "" {
				continue
			}
			if len(raw) > 64<<10 {
				return "", errors.New("Слишком большой ответ входа")
			}
			var body struct{ Token, Error string }
			if json.Unmarshal([]byte(raw), &body) != nil || body.Error != "" {
				return "", errors.New("Вход в МТС Музыку отменён")
			}
			token := body.Token
			if !validSessionToken(token) {
				return "", errSessionNoToken
			}
			return token, nil
		}
	}
}
