package main

import (
	"context"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"yago/internal/music"
	"yago/internal/store"
)

type musifyLoginUI struct {
	open, busy      bool
	sessionOnly     bool
	login, password widget.Editor
	submit, back    widget.Clickable
}

func (u *UI) finishMusifyLogin(e event) {
	u.musifyLogin.busy = false
	if e.token.Access == "" {
		u.status = "Musify не вернул сессию"
		if e.err != nil {
			u.status = "Вход Musify: " + e.err.Error()
		}
		return
	}
	u.musifyLogin.open = false
	u.musifyLogin.sessionOnly = e.err != nil
	u.services.musify.Client.SetSession(e.token.Access)
	if u.services.mode == "all" {
		u.applyServiceMode(false)
	}
	u.status = "Вход Musify выполнен"
	if u.musifyLogin.sessionOnly {
		u.status = "Вход в Musify выполнен только до закрытия: системное хранилище недоступно"
	}
}

func (u *UI) musifyLoginLayout(gtx layout.Context) layout.Dimensions {
	form := &u.musifyLogin
	for form.back.Clicked(gtx) {
		if !form.busy {
			form.open = false
			form.password.SetText("")
		}
	}
	for form.submit.Clicked(gtx) {
		if form.busy {
			continue
		}
		login, password := strings.TrimSpace(form.login.Text()), form.password.Text()
		if login == "" || password == "" {
			continue
		}
		form.password.SetText("")
		form.busy = true
		u.status = "Вход в Musify…"
		client := u.services.musify.Client
		go func() {
			ctx, cancel := context.WithTimeout(u.ctx, 20*time.Second)
			defer cancel()
			token, err := client.Login(ctx, login, password)
			result := event{kind: "musify-login-result", err: err}
			if err == nil {
				result.token = music.Token{Service: "musify", Access: token}
				result.err = store.Save(credentialKey(u.device, "musify"), result.token)
			}
			u.emit(result)
		}()
	}
	return inset(20, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.Editor(u.theme, &form.login, "Логин Musify").Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.Editor(u.theme, &form.password, "Пароль").Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.button(gtx, &form.submit, "Войти", true) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.button(gtx, &form.back, "Назад", false) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return material.Body1(u.theme, u.status).Layout(gtx) }),
		)
	})(gtx)
}
