//go:build !windows && !android

package zvuk

import (
	"context"
	"errors"
)

// BrowserLogin недоступен на этой платформе: поток входа реализован
// только для Windows (DevTools-браузер) и Android (WebView).
func BrowserLogin(parent context.Context) (LoginResult, error) {
	<-parent.Done()
	return LoginResult{}, errors.New("Вход в Звук на этой платформе недоступен")
}
