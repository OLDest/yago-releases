package main

import (
	"gioui.org/widget"
	"yago/internal/mobile"
	"yago/internal/music"
)

type navigationSnapshot struct {
	page, title, tab string
	tracks           []music.Track
	playlists        []music.Playlist
	section          librarySection
	viewWave         bool
	view             exploreView
	result           music.SearchPage
	offlineView      string
	menu             string
	refreshPlaylists bool
}

// rememberNavigation keeps bounded content history without copying playback state or widget handles.
func (u *UI) rememberNavigation() {
	if !u.navigationEnabled || u.backNavigating || u.page == "" || u.busy {
		return
	}
	if n := len(u.navigation); n > 0 {
		last := u.navigation[n-1]
		if last.page == u.page && last.title == u.title && last.tab == u.shell.tab {
			return
		}
	}
	if len(u.navigation) == 16 {
		copy(u.navigation, u.navigation[1:])
		u.navigation = u.navigation[:15]
	}
	menu := ""
	if u.disc.menu == "library" || u.disc.menu == "profile" {
		menu = u.disc.menu
	}
	u.navigation = append(u.navigation, navigationSnapshot{u.page, u.title, u.shell.tab, u.tracks, u.playlists, u.section, u.viewWave, u.disc.view, u.disc.result, u.off.view, menu, false})
}

// restoreNavigation returns to the previous content without restarting or changing the playback queue.
func (u *UI) restoreNavigation() bool {
	if len(u.navigation) == 0 {
		return false
	}
	i := len(u.navigation) - 1
	s := u.navigation[i]
	u.navigation[i] = navigationSnapshot{}
	u.navigation = u.navigation[:i]
	u.cancelLibrary()
	u.gen++
	u.busy = false
	if s.refreshPlaylists {
		u.shell.tab = s.tab
		u.load("playlists")
		return true
	}
	u.page, u.title, u.shell.tab, u.section, u.viewWave = s.page, s.title, s.tab, s.section, s.viewWave
	u.disc.view, u.disc.result, u.off.view = s.view, s.result, s.offlineView
	u.setTracks(s.tracks)
	u.playlists = s.playlists
	if u.page == "discovery" {
		u.rows = make([]widget.Clickable, u.exploreCount())
	} else if u.page == "playlists" {
		u.rows = make([]widget.Clickable, len(u.playlists))
	}
	if s.menu == "library" {
		u.libraryMenu()
	} else if s.menu == "profile" {
		u.profileMenu()
	}
	return true
}

// navigateBack dismisses the nearest transient surface before leaving a content screen.
func (u *UI) navigateBack() {
	u.backNavigating = true
	defer func() { u.backNavigating = false }()
	switch {
	case u.mts.panel != nil:
		u.closeMTS()
	case u.disc.remote.form != nil:
		u.closePlaylistForm()
	case u.services.serverForm != nil:
		u.cancelServerLogin()
	case u.musifyLogin.open:
		if !u.musifyLogin.busy {
			u.musifyLogin.open = false
			u.musifyLogin.password.SetText("")
		}
	case u.code != "" || u.authBusy:
		if u.loginCancel != nil {
			u.loginCancel()
			u.loginCancel = nil
		}
		u.code, u.authBusy = "", false
		u.gen++
	case u.off.removing != "":
		u.off.removing = ""
	case u.off.picking:
		u.off.picking, u.off.pending = false, nil
	case u.qualityMenuOpen:
		u.qualityMenuOpen = false
	case u.disc.waveOpenGroup != "":
		u.closeWaveDropdown()
	case u.disc.menu != "":
		if u.disc.menu == "loading" {
			u.cancelLibrary()
			u.gen++
			u.busy = false
		}
		u.closeMenu()
	case u.shell.expanded:
		u.shell.expanded = false
	case u.up.show:
		u.up.show = false
	case u.restoreNavigation():
	case u.page == "offline-tracks":
		u.openOffline()
	case u.page == "offline" || u.page == "device-music":
		u.navigateInterface("library")
		u.page = "home"
		u.libraryMenu()
	case (u.shell.tab != "" && u.shell.tab != "wave") || (u.section != sectionWave && u.page != "home"):
		u.navigateInterface("wave")
		u.openWave()
	default:
		_, _ = mobile.Call("minimize", "")
	}
}
