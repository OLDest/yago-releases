package main

import (
	"fmt"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"yago/internal/subsonic"
)

func (u *UI) playlistToolbarVisible() bool {
	return u.serverVisible() && !u.busy && !u.up.show && !u.off.picking && u.inlineMenu()
}

func (u *UI) playlistToolbarInput(gtx layout.Context) bool {
	if !u.playlistToolbarVisible() || u.disc.menu != "" {
		return false
	}
	s := &u.disc.remote
	if u.page == "playlists" && s.create.Clicked(gtx) {
		u.openPlaylistForm(&playlistForm{kind: "create", client: u.activeServer()})
	} else if p := u.editableServerPlaylist(); p != nil {
		if s.rename.Clicked(gtx) {
			u.openPlaylistForm(&playlistForm{kind: "rename", client: u.serverForID(p.Kind), playlist: *p})
		} else if s.delete.Clicked(gtx) {
			u.openPlaylistForm(&playlistForm{kind: "delete", client: u.serverForID(p.Kind), playlist: *p})
		}
	}
	return s.form != nil
}

func (u *UI) serverPlaylistToolbar(gtx layout.Context) layout.Dimensions {
	if !u.playlistToolbarVisible() {
		return layout.Dimensions{}
	}
	s := &u.disc.remote
	if u.page == "playlists" {
		return inset(4, func(gtx layout.Context) layout.Dimensions {
			return u.fitButton(gtx, &s.create, "+ Плейлист на сервере", false)
		})(gtx)
	}
	if u.editableServerPlaylist() == nil {
		return layout.Dimensions{}
	}
	return inset(4, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.fitButton(gtx, &s.rename, "Переименовать", false)
			}), gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.fitButton(gtx, &s.delete, "Удалить плейлист", false)
			}))
	})(gtx)
}

func (f *playlistForm) text() (title, detail, submit string) {
	if len(f.sources) > 0 {
		return "Выберите сервер", "", ""
	}
	switch f.kind {
	case "choose":
		return "Добавить в плейлист", f.track.Title, ""
	case "add":
		return "Добавить трек", f.track.Title + " → " + f.playlist.Title, "Добавить"
	case "remove":
		return "Убрать из плейлиста?", fmt.Sprintf("№ %d · %s\nИз «%s». Файл останется на сервере.", f.page*subsonic.PlaylistWindowSize+f.row+1, f.track.Title, f.playlist.Title), "Убрать"
	case "delete":
		return "Удалить плейлист с сервера?", fmt.Sprintf("«%s» · треков %d\nМузыкальные файлы останутся на сервере.", f.playlist.Title, f.playlist.TrackCount), "Удалить"
	case "rename":
		return "Новое название", "", "Сохранить"
	default:
		return "Новый плейлист", f.track.Title, "Создать"
	}
}

func (f *playlistForm) layout(gtx layout.Context, u *UI) layout.Dimensions {
	title, detail, submit := f.text()
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(480))
		gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(480))
		compact := gtx.Constraints.Max.Y < gtx.Dp(240)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return inset(12, func(gtx layout.Context) layout.Dimensions {
			line := func(s string, n int) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if s == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						label := material.Label(u.textTheme(s), 13, s)
						label.MaxLines = n
						label.Color = muted
						return label.Layout(gtx)
					})
				})
			}
			server := ""
			if len(f.sources) == 0 {
				server = f.client.Label()
			}
			if compact && (f.kind == "create" || f.kind == "rename") {
				detail = ""
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, title, 17, accent) }),
				line(server, 1), line(detail, 3),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if len(f.sources) > 0 || f.kind != "create" && f.kind != "rename" {
						return layout.Dimensions{}
					}
					if f.busy {
						gtx = gtx.Disabled()
					}
					return widget.Border{Color: muted, Width: 1, CornerRadius: 8}.Layout(gtx, inset(10, func(gtx layout.Context) layout.Dimensions {
						editor := material.Editor(u.theme, &f.name, "Название плейлиста")
						editor.TextSize = 15
						return editor.Layout(gtx)
					}))
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if len(f.choices) == 0 {
						return layout.Dimensions{}
					}
					return f.list.Layout(gtx, len(f.choices), func(gtx layout.Context, i int) layout.Dimensions {
						var name string
						if len(f.sources) > 0 {
							name = f.sources[i].Label()
						} else {
							p := f.playlists[i]
							name = fmt.Sprintf("%s · %d", p.Title, p.TrackCount)
						}
						return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return u.button(gtx, &f.choices[i], name, false)
						})
					})
				}), gap(6), line(f.message, 2),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if f.busy && f.cancelRead == nil {
								gtx = gtx.Disabled()
							}
							return u.fitButton(gtx, &f.back, "Отмена", false)
						}), gap(8),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if f.busy {
								gtx = gtx.Disabled()
							}
							if f.kind == "choose" {
								return u.fitButton(gtx, &f.create, "+ Создать", true)
							}
							if submit == "" {
								return layout.Dimensions{}
							}
							return u.fitButton(gtx, &f.submit, submit, true)
						}))
				}))
		})(gtx)
	})
}
