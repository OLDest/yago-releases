package mts

import (
	"context"
	"errors"
	"strings"
)

// The session login opens an isolated browser window on the MTS Music site,
// lets the user sign in with their MTS account there, and takes the music
// token from that page's own session — the same flow as the Zvuk login.
const sessionLoginURL = "https://music.mts.ru/"

// sessionTokenExpression reads the token from the authenticated page session.
// The origin is re-checked inside the page in case it navigated since
// getTargets. Only the site's own ya_token storage is accepted.
const sessionTokenExpression = `(function(){
 if(location.origin!=="https://music.mts.ru")return "";
 var t="";
 try{t=localStorage.getItem("ya_token")||"";}catch(e){}
 if(!t||t.length>8192||/[\r\n\x00]/.test(t))return "";
 return t;
})()`

var (
	errSessionBrowser = errors.New("Для входа в МТС Музыку нужен установленный Microsoft Edge или Google Chrome")
	errSessionWindow  = errors.New("Окно входа закрыто или недоступно")
	errSessionNoToken = errors.New("МТС Музыка не подтвердила вход в сессии")
)

// validSessionToken re-checks the transport format of a token taken from a
// session, mirroring the manual-entry validation used by the catalogue panel.
func validSessionToken(token string) bool {
	return ValidTokenText(token) && !strings.ContainsAny(token, ":;\"{}") && !strings.HasPrefix(token, "ya_token=")
}

func sessionCanceled(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("Время входа в МТС Музыку истекло")
	}
	return errors.New("Вход в МТС Музыку отменён")
}
