package main

import (
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func (u *UI) phoneButton(gtx layout.Context, b *widget.Clickable, label string, primary bool) layout.Dimensions {
	v := material.Button(u.textTheme(label), b, label)
	v.TextSize = 12
	v.CornerRadius = 10
	v.Inset = layout.Inset{Top: 12, Bottom: 12, Left: 8, Right: 8}
	if !primary {
		v.Background = panel
		v.Color = white
	}
	return v.Layout(gtx)
}

func (u *UI) usePhoneLayout(gtx layout.Context, width int) bool {
	return u.navigationEnabled || width < gtx.Dp(900)
}

// Reserve the tabs before measuring the header and player. Gio already
// subtracts system insets in app.NewContext.
func (u *UI) phoneLayout(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, u.phoneBody), layout.Rigid(u.phoneNavigation))
}

func (u *UI) phoneBody(gtx layout.Context) layout.Dimensions {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.phoneHeader(gtx)
			u.shell.contentTop = d.Size.Y
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
			return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if u.shell.tab == "search" && u.disc.view.Kind != "search" && u.disc.menu == "" && !u.up.show {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return u.label(gtx, "Найдите трек, исполнителя или альбом", 13, muted)
					})
				}
				return u.swipeContent(gtx, u.pagedContent)
			})
		}), layout.Rigid(u.interfaceStatus), layout.Rigid(u.phonePlayer))
}

// phoneHeader measures the space above rows including optional search and download status.
func (u *UI) phoneHeader(gtx layout.Context) layout.Dimensions {
	short := u.navigationEnabled && gtx.Constraints.Max.Y < gtx.Dp(330)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if short {
				return layout.Dimensions{}
			}
			return inset(12, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, u.brand), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.iconControl(gtx, &u.shell.headerProfile, profileIcon, "Профиль", u.up.available != nil)
				}))
			})(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if u.shell.tab != "search" || u.disc.menu != "" || u.up.show {
				return layout.Dimensions{}
			}
			if short {
				return inset(4, u.phoneSearch)(gtx)
			}
			return inset(12, u.phoneSearch)(gtx)
		}),
		layout.Rigid(u.offlineToolbar), layout.Rigid(u.discoveryToolbar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if short {
				if u.shell.tab == "search" && u.disc.menu == "" && !u.up.show {
					return layout.Dimensions{}
				}
				return u.viewHeading(gtx, 14)
			}
			return layout.Inset{Left: 16, Right: 16, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.viewHeading(gtx, 20) })
		}))
}

func (u *UI) phoneSearch(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return widget.Border{Color: muted, CornerRadius: 10, Width: 1}.Layout(gtx, inset(10, func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(u.textTheme(u.editor.Text()), &u.editor, "Трек или исполнитель")
				e.TextSize = 14
				return e.Layout(gtx)
			}))
		}), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.phoneButton(gtx, &u.search, "Найти", true) }))
}

// phoneNavigation exposes four destinations with touch-sized labeled icons.
func (u *UI) phoneNavigation(gtx layout.Context) layout.Dimensions {
	tab := u.shell.tab
	if tab == "" {
		tab = "wave"
		if u.section != sectionWave {
			tab = "library"
		}
	}
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			d := u.navigationTab(gtx, &u.wave, waveIcon, "Волна", tab == "wave")
			if u.disc.menu == "waves" {
				return u.menuDropdown(gtx, d, false)
			}
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return u.navigationTab(gtx, &u.shell.search, searchIcon, "Поиск", tab == "search")
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return u.navigationTab(gtx, &u.shell.library, libraryIcon, "Библиотека", tab == "library")
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return u.navigationTab(gtx, &u.shell.profile, profileIcon, "Профиль", tab == "profile")
		}))
}

// phonePlayer opens the full player from the title area, separate from transport clicks.
func (u *UI) phonePlayer(gtx layout.Context) layout.Dimensions {
	if u.current.ID == "" {
		return layout.Dimensions{}
	}
	return widget.Border{Color: muted, Width: 1}.Layout(gtx, inset(6, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(u.seekBar), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return u.shell.expand.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: 8, Top: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									l := material.Label(u.textTheme(u.current.Title), 14, u.current.Title)
									l.MaxLines = 1
									return l.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									l := material.Label(u.textTheme(u.current.Artist()), 11, u.current.Artist())
									l.Color = muted
									l.MaxLines = 1
									return l.Layout(gtx)
								}))
						})
					})
				}), layout.Rigid(u.transportIcon), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.iconControl(gtx, &u.next, nextIcon, "Следующий трек", false)
				}))
		}))
	}))
}

// phoneTransport keeps previous, pause, next and like available in the full player.
func (u *UI) phoneTransport(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.iconControl(gtx, &u.previous, previousIcon, "Предыдущий трек", false)
			})
		}),
		layout.Rigid(u.transportIcon),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.iconControl(gtx, &u.next, nextIcon, "Следующий трек", false)
			})
		}), layout.Rigid(u.currentLike), layout.Rigid(u.currentDislike))
}
func (u *UI) phoneTime(gtx layout.Context) layout.Dimensions {
	s := u.player.Snapshot()
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.phoneButton(gtx, &u.rewind, "−15 с", false) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.playbackClock(gtx, s.Position, float64(u.current.DurationMS)/1000, 11)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.phoneButton(gtx, &u.forward, "+15 с", false) }))
}
