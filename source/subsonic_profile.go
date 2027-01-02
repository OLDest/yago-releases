package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"yago/internal/music"
	"yago/internal/store"
	"yago/internal/subsonic"
)

// Keep the server and its credentials together in the platform credential store.
// An empty user selects API key authentication only in the explicit key mode.
type serverCredentials struct {
	Server, User, Secret string
}

func (c serverCredentials) token() music.Token {
	b, _ := json.Marshal(c)
	return music.Token{Service: "subsonic", Access: string(b)}
}

// A sleeping NAS must not hold up startup or invalidate the saved profile.
func (u *UI) restoreSubsonic(id uint64) {
	k := credentialKey(u.device, "subsonic")
	dir := stateDir
	// Only an accepted restore (including a confirmed empty keyring) allows
	// replacing the shared profile record. Another sign-in may cancel this read.
	u.services.serverWarning = "Не удалось прочитать сохранённые профили сервера"
	go func() {
		t, err := store.Load(k)
		e := event{featureID: id, kind: "service-restored-empty", token: music.Token{Service: "subsonic"}}
		if err == nil {
			e.kind = "service-restored"
			selected, _ := os.ReadFile(filepath.Join(dir, "server-selected"))
			e.serverProfiles, e.serverAPI, e.err = decodeServerProfiles(t, music.ID(selected))
			if e.err == nil {
				e.account = e.serverAPI.Backend.(*subsonic.Client).Identity()
			}
		} else if !errors.Is(err, store.ErrNoCredential) {
			e.kind = "service-restored"
			e.err = errors.New("Не удалось открыть хранилище данных сервера")
		}
		u.emit(e)
	}()
}

type serverLogin struct {
	server, user, secret   widget.Editor
	submit, cancel, method widget.Clickable
	keyMode, selectServer  bool
	message                string
	stop                   context.CancelFunc
	list                   layout.List
	listHeight             int
}

func (u *UI) openServerLogin() {
	f := &serverLogin{}
	f.list.Axis = layout.Vertical
	f.server = widget.Editor{SingleLine: true, Submit: true, InputHint: key.HintURL}
	f.user = widget.Editor{SingleLine: true, Submit: true}
	f.secret = widget.Editor{SingleLine: true, Submit: true, Mask: '•', InputHint: key.HintPassword}
	u.services.serverForm = f
}

func (u *UI) cancelServerLogin() {
	f := u.services.serverForm
	if f.stop != nil {
		f.stop()
		u.services.authID++
	}
	u.services.serverForm = nil
}

func (u *UI) updateServerLogin(gtx layout.Context) {
	f := u.services.serverForm
	esc, _ := gtx.Event(key.Filter{Name: key.NameEscape})
	if f.cancel.Clicked(gtx) || esc != nil {
		u.cancelServerLogin()
		return
	}
	if f.stop != nil {
		return
	}
	if f.method.Clicked(gtx) {
		f.keyMode = !f.keyMode
		f.message = ""
		f.secret.SetText("")
		f.list.ScrollTo(0)
	}
	submit := f.submit.Clicked(gtx)
	for _, ed := range []*widget.Editor{&f.server, &f.user, &f.secret} {
		for {
			ev, ok := ed.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); !ok {
				continue
			}
			switch {
			case ed == &f.secret:
				submit = true
			case ed == &f.server && !f.keyMode:
				f.list.ScrollTo(1)
				gtx.Execute(key.FocusCmd{Tag: &f.user})
			default:
				f.list.ScrollTo(2)
				gtx.Execute(key.FocusCmd{Tag: &f.secret})
			}
		}
	}
	if submit {
		u.submitServerLogin()
	}
}

func (u *UI) submitServerLogin() {
	f := u.services.serverForm
	c := serverCredentials{Server: strings.TrimSpace(f.server.Text()), User: strings.TrimSpace(f.user.Text()), Secret: f.secret.Text()}
	if f.keyMode {
		c.User = ""
		c.Secret = strings.TrimSpace(c.Secret)
	} else if c.User == "" {
		f.message = "Введите имя пользователя"
		return
	}
	if c.Secret == "" {
		f.message = "Введите пароль или ключ API"
		return
	}
	client, err := subsonic.New(c.Server, c.User, c.Secret)
	if err != nil {
		f.message = err.Error()
		return
	}
	ctx, cancel := context.WithTimeout(u.ctx, 15*time.Second)
	f.stop = cancel
	f.message = "Проверяем подключение…"
	u.services.authID++
	id := u.services.authID
	go func() {
		defer cancel()
		account, err := client.Account(ctx)
		e := event{kind: "subsonic-login", featureID: id, account: account, err: err}
		if err == nil {
			e.serverAPI = &music.API{Backend: client}
			e.token = c.token()
		}
		u.emit(e)
	}()
}

func (u *UI) finishServerLogin(e event) {
	f := u.services.serverForm
	if f == nil || f.stop == nil || e.featureID != u.services.authID {
		return
	}
	f.stop = nil
	if e.err != nil {
		f.message = e.err.Error()
		if errors.Is(e.err, context.DeadlineExceeded) {
			f.message = "Сервер не ответил. Проверьте адрес и сеть."
		}
		return
	}
	u.services.serverForm = nil
	var credentials serverCredentials
	if json.Unmarshal([]byte(e.token.Access), &credentials) != nil {
		u.status = "Ошибка входа в профиль"
		return
	}
	profile := serverProfile{credentials, e.serverAPI}
	found := false
	for i, p := range u.services.servers {
		if p.client().Identity().UID == e.account.UID {
			u.services.servers[i] = profile
			found = true
			break
		}
	}
	if !found {
		u.services.servers = append(u.services.servers, profile)
	}
	u.selectServer(e.serverAPI)
	u.updateServerGroup()
	if u.services.mode != "all" || f.selectServer {
		u.services.mode = "subsonic"
	}
	u.applyServiceMode(true)
	u.status = "Сервер подключён"
	if u.services.serverWarning != "" {
		u.status = "Подключено до выхода. Сохранённые профили не удалось прочитать, они не изменены."
	} else if err := saveServerProfiles(u.device, u.services.servers); err != nil {
		u.status = "Сервер подключён до выхода. Системное хранилище недоступно."
	} else if err = os.WriteFile(filepath.Join(stateDir, "service-mode"), []byte(u.services.mode), 0600); err != nil || u.rememberServerSelection() != nil {
		u.status = "Подключено. Не удалось сохранить выбор источника."
	}
	u.showServerLibrary()
}

// Keep the actions pinned when the Android keyboard reduces the available height.
func (f *serverLogin) layout(gtx layout.Context, u *UI) layout.Dimensions {
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(480))
		gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(480))
		gtx.Constraints.Min = gtx.Constraints.Max
		return inset(14, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, "Navidrome / Subsonic", 20, accent) }), gap(10),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if f.stop != nil {
						gtx = gtx.Disabled()
					}
					height := gtx.Constraints.Max.Y
					if height != f.listHeight {
						f.listHeight = height
						switch {
						case height > gtx.Dp(320):
							f.list.ScrollTo(0)
						case gtx.Focused(&f.secret):
							f.list.ScrollTo(2)
						case gtx.Focused(&f.user):
							f.list.ScrollTo(1)
						}
					}
					return f.list.Layout(gtx, 5, func(gtx layout.Context, i int) layout.Dimensions {
						switch i {
						case 0:
							return f.field(gtx, u, &f.server, "Адрес сервера", "https://music.example.org")
						case 1:
							if f.keyMode {
								return layout.Dimensions{}
							}
							return f.field(gtx, u, &f.user, "Имя пользователя", "Логин на сервере")
						case 2:
							if f.keyMode {
								return f.field(gtx, u, &f.secret, "Ключ API", "Ключ OpenSubsonic")
							}
							return f.field(gtx, u, &f.secret, "Пароль", "Пароль на сервере")
						case 3:
							label := "Использовать ключ API"
							if f.keyMode {
								label = "Войти по паролю"
							}
							return u.button(gtx, &f.method, label, false)
						default:
							note := "Укажите адрес с https:// или http://. HTTP доступен только в локальной сети."
							if f.keyMode {
								note = "Для ключа API нужен HTTPS и поддержка входа по ключу на сервере."
							}
							return layout.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.label(gtx, note, 13, muted) })
						}
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if f.message == "" {
						return layout.Spacer{Height: 8}.Layout(gtx)
					}
					return layout.Inset{Top: 6, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.label(gtx, f.message, 13, white) })
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return u.button(gtx, &f.cancel, "Назад", false) }), gap(8),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if f.stop != nil {
								gtx = gtx.Disabled()
							}
							return u.button(gtx, &f.submit, "Подключить", true)
						}))
				}))
		})(gtx)
	})
}

func (f *serverLogin) field(gtx layout.Context, u *UI, ed *widget.Editor, label, hint string) layout.Dimensions {
	compact := f.listHeight < gtx.Dp(300)
	padding, space := 12, 12
	if compact {
		padding, space = 9, 7
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if compact {
				return layout.Dimensions{}
			}
			return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.label(gtx, label, 13, muted) })
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			border := muted
			if gtx.Focused(ed) {
				border = accent
			}
			return widget.Border{Color: border, Width: 1, CornerRadius: 9}.Layout(gtx, inset(unit.Dp(padding), func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(u.theme, ed, hint)
				e.TextSize = 15
				return e.Layout(gtx)
			}))
		}), gap(unit.Dp(space)))
}
