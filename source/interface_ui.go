package main

import (
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
	"image"
	"runtime"
	"yago/internal/mobile"
	"yago/internal/music"
)

// interfaceUI keeps presentation state separate from the playback controller.
type interfaceUI struct {
	deviceFolder                                                                 widget.Clickable
	voice                                                                        widget.Clickable
	listening                                                                    bool
	contentTop                                                                   int
	rowAnchor                                                                    image.Rectangle
	profile, headerProfile, search, library, expand, collapse, listMenu, dislike widget.Clickable
	volume                                                                       widget.Float
	tab                                                                          string
	expanded, rowMenu                                                            bool
	actionTrack                                                                  music.Track
	dislikeTrackID                                                               music.ID
}

var profileIcon = feedbackIcon(icons.ActionAccountCircle)
var searchIcon = feedbackIcon(icons.ActionSearch)
var libraryIcon = feedbackIcon(icons.AVLibraryMusic)
var waveIcon = feedbackIcon(icons.AVEqualizer)
var moreIcon = feedbackIcon(icons.NavigationMoreVert)
var settingsIcon = feedbackIcon(icons.ImageTune)
var refreshIcon = feedbackIcon(icons.NavigationRefresh)
var playIcon = feedbackIcon(icons.AVPlayArrow)
var pauseIcon = feedbackIcon(icons.AVPause)
var previousIcon = feedbackIcon(icons.AVSkipPrevious)
var nextIcon = feedbackIcon(icons.AVSkipNext)
var shuffleIcon = feedbackIcon(icons.AVShuffle)
var volumeIcon = feedbackIcon(icons.AVVolumeUp)
var mutedIcon = feedbackIcon(icons.AVVolumeOff)
var backIcon = feedbackIcon(icons.NavigationArrowBack)
var downloadIcon = feedbackIcon(icons.FileFileDownload)
var dislikeIcon = feedbackIcon(icons.ActionThumbDown)

// iconControl draws an accessible 48dp control without a separate button panel.
func (u *UI) iconControl(gtx layout.Context, click *widget.Clickable, icon *widget.Icon, label string, selected bool) layout.Dimensions {
	v := material.IconButton(u.theme, click, icon, label)
	v.Size, v.Inset = 22, layout.UniformInset(13)
	v.Background, v.Color = bg, white
	if selected {
		v.Color = accent
	}
	return v.Layout(gtx)
}

// inlineMenu reports menus that draw at their anchor rather than replacing content.
func (u *UI) inlineMenu() bool {
	switch u.disc.menu {
	case "", "actions", "waves", "list-actions":
		return true
	}
	return false
}

// interfaceInputs changes navigation and volume without rebuilding playback queues.
func (u *UI) interfaceInputs(gtx layout.Context) {
	if u.shell.deviceFolder.Clicked(gtx) {
		u.openDeviceMusic(false)
	}
	for u.shell.profile.Clicked(gtx) || u.shell.headerProfile.Clicked(gtx) {
		u.navigateInterface("profile")
		u.profileMenu()
	}
	for u.shell.library.Clicked(gtx) {
		u.navigateInterface("library")
		u.libraryMenu()
	}
	for u.shell.search.Clicked(gtx) {
		u.navigateInterface("search")
	}
	for u.shell.expand.Clicked(gtx) {
		u.closeMenu()
		u.shell.expanded = true
	}
	for u.shell.collapse.Clicked(gtx) {
		u.closeMenu()
		u.shell.expanded = false
	}
	for u.shell.listMenu.Clicked(gtx) {
		if u.disc.menu == "list-actions" {
			u.closeMenu()
		} else {
			u.showMenu("list-actions", u.listActions())
		}
	}
	for u.shell.dislike.Clicked(gtx) {
		if t := u.current; t.ID != "" && t.ID == u.shell.dislikeTrackID {
			u.moderateTrack(menuEntry{Action: "dislike", ID: t.ID}, t)
		}
	}
	if u.shell.volume.Update(gtx) {
		u.changeVolume(u.shell.volume.Value - u.volume)
	}
}

// navigateInterface dismisses unconfirmed dialogs when choosing another destination.
func (u *UI) navigateInterface(tab string) {
	if u.deviceScanning {
		u.cancelLibrary()
		u.busy = false
	}
	if tab != u.shell.tab || u.disc.menu == "library" || u.disc.menu == "profile" {
		u.rememberNavigation()
	}
	u.shell.tab, u.shell.expanded = tab, false
	u.off.picking, u.off.pending, u.off.removing = false, nil, ""
	u.up.show = false
	u.closeMenu()
}

// profileMenu gathers occasional actions instead of exposing another toolbar.
func (u *UI) profileMenu() {
	label := "Обновления"
	if u.up.available != nil {
		label = "Доступно обновление"
	}
	items := []menuEntry{
		{Label: "Оффлайн и память", Action: "offline-settings"},
		{Label: "Аккаунты", Action: "profile-accounts"},
		{Label: "Источники музыки", Action: "profile-sources"},
		{Label: "История прослушивания", Action: "open-history"},
		{Label: "Блокировки", Action: "blocks"},
		{Label: label, Action: "open-updates"},
	}
	if runtime.GOOS == "android" {
		items = append([]menuEntry{{Label: "Кнопки на руле", Action: "steering-wheel-settings"}}, items...)
	}
	u.showMenu("profile", u.volumeKeyMenu(items))
}

// libraryMenu keeps downloaded music together with the other personal collections.
func (u *UI) libraryMenu() {
	items := []menuEntry{
		{Label: "Любимое", Action: "open-likes"},
		{Label: "Плейлисты", Action: "open-playlists"},
		{Label: "Загруженное", Action: "open-downloads"},
		{Label: "История", Action: "open-history"},
	}
	if u.serverVisible() {
		items = append(items, menuEntry{Label: "Альбомы на сервере", Action: "server-albums"}, menuEntry{Label: "Исполнители на сервере", Action: "server-artists"}, menuEntry{Label: "Подборки сервера", Action: "server-browse"})
	}
	items = append(u.withDeviceSource(items), menuEntry{Label: "МТС Музыка", Action: "mts-catalog"})
	u.showMenu("library", items)
}

// interfaceAction routes the new navigation to existing library and service actions.
func (u *UI) interfaceAction(x menuEntry) bool {
	if u.offlineOptionAction(x) {
		return true
	}
	switch x.Action {
	case "mts-catalog":
		u.openMTS()
	case "volume-keys":
		u.toggleVolumeKeys()
	case "steering-wheel-settings":
		if _, err := mobile.Call("steeringWheelSettings", ""); err != nil {
			u.status = "Не удалось открыть настройки кнопок руля"
		}
	case "profile-accounts":
		u.closeMenu()
		u.openAccountsMenu()
	case "profile-sources":
		u.closeMenu()
		u.openSourcesMenu()
	case "server-browse":
		u.showMenu("server-browse", []menuEntry{
			{Label: "Недавно прослушанные альбомы", Action: "server-collection", Group: "recent"},
			{Label: "Часто слушаю", Action: "server-collection", Group: "frequent"},
			{Label: "Недавно добавленные альбомы", Action: "server-collection", Group: "newest"},
			{Label: "Альбомы с высокой оценкой", Action: "server-collection", Group: "highest"},
			{Label: "Любимые альбомы", Action: "server-collection", Group: "starred"},
		})
	case "server-collection":
		u.navigateInterface("library")
		u.loadExplore(exploreView{Kind: "server", Type: x.Group, Title: x.Label})
	case "server-rate":
		u.serverRatingMenu(x.ID)
	case "server-set-rating":
		u.rateServerTrack(x)
	case "server-albums", "server-artists":
		u.navigateInterface("library")
		kind := "album"
		if x.Action == "server-artists" {
			kind = "artist"
		}
		u.loadExplore(exploreView{Kind: "server", Type: kind, Title: x.Label})
	case "open-likes", "open-playlists", "open-downloads", "open-history":
		u.navigateInterface("library")
		switch x.Action {
		case "open-likes":
			u.load("likes")
		case "open-playlists":
			u.load("playlists")
		case "open-downloads":
			u.openOffline()
		case "open-history":
			u.loadExplore(exploreView{Kind: "history", Title: "История прослушивания"})
		}
	case "open-updates":
		u.closeMenu()
		u.up.show = true
	case "save-track":
		t := u.shell.actionTrack
		u.closeMenu()
		u.pickOfflineSave([]music.Track{t})
	case "save-list":
		u.closeMenu()
		u.pickOfflineSave(u.tracks)
	case "remove-downloaded":
		u.off.removing = u.shell.actionTrack.ID
		u.closeMenu()
	case "quality-basic", "quality-high", "quality-lossless":
		u.closeMenu()
		q := music.High
		if x.Action == "quality-basic" {
			q = music.Normal
		} else if x.Action == "quality-lossless" {
			q = music.Lossless
		}
		u.selectQuality(q)
	case "seek-back", "seek-forward":
		u.closeMenu()
		delta := float64(-15)
		if x.Action == "seek-forward" {
			delta = 15
		}
		u.seekTo(max(0, min(float64(u.current.DurationMS)/1000-1, u.player.Snapshot().Position+delta)))
	default:
		return false
	}
	return true
}

// desktopLayout gives search, collections, music and transport one clear row each.
func (u *UI) desktopLayout(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.desktopHeader(gtx)
			u.shell.contentTop = d.Size.Y + gtx.Dp(12)
			return d
		}),
		layout.Flexed(1, inset(12, func(gtx layout.Context) layout.Dimensions { return u.swipeContent(gtx, u.pagedContent) })),
		layout.Rigid(u.interfaceStatus),
		layout.Rigid(u.playerBar))
}

// desktopHeader measures the actual space above rows for contextual-menu placement.
func (u *UI) desktopHeader(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(inset(12, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(u.brand), gap(32), layout.Flexed(1, u.phoneSearch), gap(20),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.iconControl(gtx, &u.shell.headerProfile, profileIcon, "Профиль и настройки", u.up.available != nil)
				}))
		})),
		layout.Rigid(inset(12, u.desktopNavigation)),
		layout.Rigid(u.offlineToolbar),
		layout.Rigid(u.discoveryToolbar),
		layout.Rigid(inset(16, func(gtx layout.Context) layout.Dimensions { return u.viewHeading(gtx, 23) })))
}

// desktopNavigation keeps only collection destinations in the main navigation.
func (u *UI) desktopNavigation(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := u.button(gtx, &u.wave, "Волна", u.section == sectionWave)
			if u.disc.menu == "waves" {
				return u.menuDropdown(gtx, d, true)
			}
			return d
		}), gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &u.likes, "Любимое", u.section == sectionLikes)
		}), gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &u.lists, "Плейлисты", u.section == sectionPlaylists)
		}), gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &u.off.open, "Загруженное", u.isOfflineView() && !u.isDeviceMusicView())
		}), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &u.shell.deviceFolder, "Папка с музыкой", u.isDeviceMusicView())
			})
		}))
}

// interfaceStatus keeps the retry-limit explanation visible instead of replacing it with a raw error.
func (u *UI) interfaceStatus(gtx layout.Context) layout.Dimensions {
	status := u.status
	terminalFailure := u.stopped && u.failedTracks >= maxFailedTracks && !u.queueOffline
	if terminalFailure {
		status = audioUnavailableStatus
	} else if u.player != nil {
		if err := u.player.Snapshot().Error; err != "" {
			status = err
		}
	}
	if status == "" || status == "Воспроизведение восстановлено" || status == "Очередь закончилась" {
		return layout.Dimensions{}
	}
	return inset(6, func(gtx layout.Context) layout.Dimensions {
		l := material.Label(u.textTheme(status), 11, status)
		l.Color, l.MaxLines = muted, 2
		if terminalFailure {
			l.MaxLines = 0
		}
		return l.Layout(gtx)
	})(gtx)
}

// transportIcon reuses the controller's existing pause toggle with a clear visual state.
func (u *UI) transportIcon(gtx layout.Context) layout.Dimensions {
	icon, label := playIcon, "Воспроизвести"
	if u.player.Snapshot().Playing {
		icon, label = pauseIcon, "Пауза"
	}
	v := material.IconButton(u.theme, &u.pause, icon, label)
	v.Size, v.Inset, v.Background, v.Color = 26, layout.UniformInset(11), accent, bg
	return v.Layout(gtx)
}

// currentLike draws the same like action used by track rows and media-session commands.
func (u *UI) currentLike(gtx layout.Context) layout.Dimensions {
	if !supportsFeedback(u.current.ID) {
		return layout.Dimensions{}
	}
	liked, icon := u.trackLiked(u.current), rowLikeIcon
	if liked {
		icon = rowLikedIcon
	}
	return u.iconControl(gtx, &u.like, icon, "Нравится / снять лайк", liked)
}

// currentDislike rejects the currently playing song using the existing feedback controller.
func (u *UI) currentDislike(gtx layout.Context) layout.Dimensions {
	if !supportsFeedback(u.current.ID) {
		return layout.Dimensions{}
	}
	u.shell.dislikeTrackID = u.current.ID
	if u.current.ID == "" {
		gtx = gtx.Disabled()
	}
	return u.iconControl(gtx, &u.shell.dislike, dislikeIcon, "Не рекомендовать текущий трек", false)
}

// volumeControl synchronizes the slider with keyboard and media-session volume changes.
func (u *UI) volumeControl(gtx layout.Context) layout.Dimensions {
	u.shell.volume.Value = u.volume
	icon := volumeIcon
	if u.muted {
		icon = mutedIcon
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.iconControl(gtx, &u.mute, icon, "Выключить / включить звук", u.muted)
		}), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = gtx.Dp(100), gtx.Dp(100)
			return material.Slider(u.theme, &u.shell.volume).Layout(gtx)
		}))
}

// playerDetails keeps technical quality information in the expanded player.
func (u *UI) playerDetails(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, u.current.Title, 22, white) }), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.label(gtx, u.current.Artist()+u.sourceSuffix(string(u.current.ID))+u.streamLabel(), 12, muted)
		}), gap(24), layout.Rigid(u.seekBar), layout.Rigid(u.phoneTime), gap(16),
		layout.Rigid(u.phoneTransport), gap(16), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(u.shuffleButton), gap(12),
				layout.Rigid(u.qualityButton), layout.Flexed(1, layout.Spacer{}.Layout), layout.Rigid(u.trackActionsButton))
		}))
}

// fullPlayer is opened by tapping the mini-player; it never changes the playback queue.
func (u *UI) fullPlayer(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(inset(12, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.iconControl(gtx, &u.shell.collapse, backIcon, "Свернуть плеер", false)
				}), layout.Flexed(1, u.brand))
		})),
		layout.Flexed(1, inset(20, func(gtx layout.Context) layout.Dimensions { return layout.Center.Layout(gtx, u.playerDetails) })),
		layout.Rigid(u.interfaceStatus))
}

// navigationTab has one distinct hit area for its icon and label.
func (u *UI) navigationTab(gtx layout.Context, click *widget.Clickable, icon *widget.Icon, label string, selected bool) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 10, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				c := muted
				if selected {
					c = accent
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X, gtx.Constraints.Max.X = gtx.Dp(24), gtx.Dp(24)
						return icon.Layout(gtx, c)
					}), gap(4), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.label(gtx, label, unit.Sp(11), c) }))
			})
		})
	})
}
