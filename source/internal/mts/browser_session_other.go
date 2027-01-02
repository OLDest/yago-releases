//go:build !windows && !android && !linux

package mts

import (
	"context"
	"errors"
)

// SessionReady reports whether an isolated login window can be opened here.
func SessionReady() bool { return false }

func SessionLogin(context.Context) (string, error) {
	return "", errors.New("Вход в МТС Музыку недоступен на этой платформе")
}
