//go:build !windows && !android && !linux

package zvuk

import (
	"context"
	"errors"
)

func BrowserLogin(context.Context) (LoginResult, error) {
	return LoginResult{}, errors.New("Вход в Звук недоступен на этой платформе")
}
