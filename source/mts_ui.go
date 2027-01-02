package main

import (
	"io"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"yago/internal/mts"
	"yago/internal/music"
)

// Keep paste separate from submission. The clipboard may hold unrelated text.
// A panel-specific target also keeps late replies out of the search editor.
func (p *mtsPanel) pasteToken(gtx layout.Context) {
	if p.paste.Clicked(gtx) {
		p.pasting = true
		p.message = ""
		gtx.Execute(clipboard.ReadCmd{Tag: &p.pasting})
	}
	if !p.pasting {
		return
	}
	ev, ok := gtx.Event(transfer.TargetFilter{Target: &p.pasting, Type: "application/text"})
	if !ok {
		return
	}
	p.pasting = false
	data, ok := ev.(transfer.DataEvent)
	if !ok || data.Type != "application/text" {
		return
	}
	r := data.Open()
	defer r.Close()
	buf, err := io.ReadAll(io.LimitReader(r, mts.MaxTokenBytes+1))
	if err != nil || len(buf) > mts.MaxTokenBytes {
		p.message = "Не удалось вставить токен. Скопируйте только значение ya_token."
		return
	}
	token := strings.TrimSpace(string(buf))
	if token == "" {
		p.message = "Буфер пуст. Скопируйте ya_token."
		return
	}
	if err := checkMTSInput(token); err != nil {
		p.message = err.Error()
		return
	}
	p.field.SetText(token)
	p.message = "Нажмите «Применить», чтобы проверить и сохранить токен."
}

// Reveal only the pending token. Restored credentials never enter the editor.
func (p *mtsPanel) reviewToken(gtx layout.Context) {
	if p.reveal.Clicked(gtx) && p.field.Len() > 0 {
		if p.field.Mask == 0 {
			p.hideAt = time.Time{}
		} else {
			p.hideAt = gtx.Now.Add(15 * time.Second)
		}
	}
	if p.hideAt.IsZero() || !gtx.Now.Before(p.hideAt) || p.field.Len() == 0 {
		p.hideAt = time.Time{}
		p.field.Mask = '•'
		return
	}
	p.field.Mask = 0
	gtx.Execute(op.InvalidateCmd{At: p.hideAt})
}

func (u *UI) updateMTS(gtx layout.Context) {
	p := u.mts.panel
	esc, _ := gtx.Event(key.Filter{Name: key.NameEscape})
	if p.close.Clicked(gtx) || esc != nil {
		u.closeMTS()
		return
	}
	if p.stop != nil {
		return
	}
	if p.logout.Clicked(gtx) {
		u.loadMTS("logout", 0, music.Playlist{})
		return
	}
	if u.mts.client == nil && !p.field.ReadOnly && p.login.authorize != nil && p.browser.Clicked(gtx) {
		u.loadMTS("browser", 0, music.Playlist{})
		return
	}
	submit := p.submit.Clicked(gtx)
	for {
		ev, ok := p.field.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			if u.mts.client != nil {
				submit = true
			}
		case widget.ChangeEvent:
			p.pasting = false
		}
	}
	if u.mts.client == nil {
		if submit && !p.pasting {
			u.loadMTS("login", 0, music.Playlist{})
		} else if p.interactive {
			if p.login.authorize == nil {
				p.pasteToken(gtx)
			}
			p.reviewToken(gtx)
		}
		return
	}
	switch {
	case submit:
		u.loadMTS("search", 0, music.Playlist{})
	case p.likes.Clicked(gtx):
		u.loadMTS("likes", 0, music.Playlist{})
	case p.playlists.Clicked(gtx):
		u.loadMTS("playlists", 0, music.Playlist{})
	default:
		page := p.data.page
		if p.prev.Clicked(gtx) && page > 0 {
			page--
		}
		if p.next.Clicked(gtx) && p.data.more {
			page++
		}
		if page != p.data.page {
			action := p.data.action
			if action == "search" {
				action = "search-page"
			}
			u.loadMTS(action, page, music.Playlist{})
			return
		}
		for i := range p.rows {
			if !p.rows[i].Clicked(gtx) {
				continue
			}
			if len(p.data.playlists) > 0 {
				u.loadMTS("playlist", 0, p.data.playlists[i])
			} else {
				u.playMTS(i)
			}
			break
		}
	}
}

func (u *UI) mtsLayout(gtx layout.Context) layout.Dimensions {
	p := u.mts.panel
	connected := u.mts.client != nil
	beforeLogin := !connected && p.login.authorize != nil && p.stop == nil && !p.field.ReadOnly
	button := func(c *widget.Clickable, title string, selected bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.loggingOut || (p.stop != nil && c != &p.close) ||
				(c == &p.submit && !connected && (p.field.Len() == 0 || p.pasting)) ||
				(c == &p.prev && p.data.page == 0) || (c == &p.next && !p.data.more) {
				gtx = gtx.Disabled()
			}
			return u.fitButton(gtx, c, title, selected)
		})
	}
	return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(680))
		gtx.Constraints.Min = gtx.Constraints.Max
		return inset(12, func(gtx layout.Context) layout.Dimensions {
			line := layout.Flex{Alignment: layout.Middle}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return line.Layout(gtx, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return u.label(gtx, "МТС Музыка", 18, accent)
					}), button(&p.close, "Закрыть", false))
				}), gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !beforeLogin {
						return layout.Dimensions{}
					}
					return u.label(gtx, "Войдите в аккаунт МТС в отдельном окне входа. YaGo получит токен из сессии этого входа. Проверка и сохранение начнутся по кнопке «Применить».", 14, accent)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !connected && p.login.authorize != nil && !p.field.ReadOnly {
						return layout.Dimensions{}
					}
					label, hint := "Применить", "Личный ya_token"
					if connected {
						label, hint = "Найти", "Трек или исполнитель"
					}
					return line.Layout(gtx, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if p.stop != nil {
							gtx = gtx.Disabled()
						}
						return widget.Border{Color: muted, Width: 1, CornerRadius: 8}.Layout(gtx, inset(10, func(gtx layout.Context) layout.Dimensions {
							e := material.Editor(u.theme, &p.field, hint)
							e.TextSize = 15
							return e.Layout(gtx)
						}))
					}), gap(6), button(&p.submit, label, true))
				}), gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					var buttons []layout.FlexChild
					if connected {
						buttons = append(buttons, button(&p.likes, "Любимое", p.data.action == "likes"), gap(6), button(&p.playlists, "Плейлисты", p.data.action == "playlists" || p.data.action == "playlist"))
					} else if p.field.Len() > 0 {
						name := "Показать токен"
						if p.field.Mask == 0 {
							name = "Скрыть токен"
						}
						buttons = append(buttons, button(&p.reveal, name, false))
					} else if p.login.authorize != nil {
						buttons = append(buttons, button(&p.browser, "Войти через МТС ID", false))
					} else {
						buttons = append(buttons, button(&p.paste, "Вставить токен", false))
					}
					if connected || p.saved && !p.field.ReadOnly {
						buttons = append(buttons, gap(6), button(&p.logout, "Выйти", false))
					}
					return line.Layout(gtx, buttons...)
				}), gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if p.message == "" {
						return layout.Dimensions{}
					}
					return u.label(gtx, p.message, 13, accent)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if !connected {
						return p.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
							help := "Нажмите «Войти через МТС ID» — откроется окно входа на сайте МТС. Номер и код из СМС вводятся там."
							if p.field.ReadOnly {
								help = "Токен ещё не сохранён. Чтобы отменить подключение, закройте окно."
							} else if p.login.authorize != nil {
								help = "Войдите в аккаунт МТС в открывшемся окне и вернитесь в YaGo."
							}
							return u.label(gtx, help+"\n\nВводите номер и код из СМС только на сайте МТС. По кнопке «Применить» YaGo проверит токен на api.music.yandex.net и сохранит его в системном хранилище.", 14, muted)
						})
					}
					if p.stop != nil {
						gtx = gtx.Disabled()
					}
					return p.list.Layout(gtx, len(p.rows)+1, func(gtx layout.Context, i int) layout.Dimensions {
						if i == 0 {
							note := u.mts.account.DisplayName
							if u.mts.sessionOnly {
								note += " · вход до закрытия YaGo"
							}
							return inset(6, func(gtx layout.Context) layout.Dimensions { return u.label(gtx, note, 13, muted) })(gtx)
						}
						return u.mtsRow(gtx, i-1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !p.data.more && p.data.page == 0 {
						return layout.Dimensions{}
					}
					return line.Layout(gtx, button(&p.prev, "Назад", false), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return u.label(gtx, "Стр. "+strconv.Itoa(p.data.page+1), 13, muted)
						})
					}), button(&p.next, "Далее", false))
				}))
		})(gtx)
	})
}

func (u *UI) mtsRow(gtx layout.Context, i int) layout.Dimensions {
	p := u.mts.panel
	var title, sub string
	if len(p.data.playlists) > 0 {
		pl := p.data.playlists[i]
		title, sub = pl.Title, "Треков · "+strconv.Itoa(pl.TrackCount)
	} else {
		t := p.data.tracks[i]
		title, sub = t.Title, t.Artist()
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return p.rows[i].Layout(gtx, inset(10, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, title, 15, white) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, sub, 13, muted) }))
	}))
}
