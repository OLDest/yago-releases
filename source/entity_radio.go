package main

import (
	"strings"
	"yago/internal/music"
)

func (u *UI) startEntityRadio(x menuEntry) {
	if u.api == nil || x.ID == "" || music.IsMTS(x.ID) && !(u.waveMixed() || u.services.mode == "mts") || u.waveAPI() == nil {
		return
	}
	y, z := u.disc.prefs.Seeds, u.disc.prefs.ZvukSeeds
	ny, nz := cloneWaveSeeds(y), cloneWaveSeeds(z)
	delete(nz, "context")
	server := u.disc.prefs.ServerSeeds
	ns := cloneWaveSeeds(server)
	delete(ns, "context")
	if music.IsSubsonic(x.ID) {
		client := u.serverForID(x.ID)
		if client == nil || !u.serverVisible() || (!u.waveMixed() && client != u.activeServer()) || (x.Group != "artist" && x.Group != "album" && x.Group != "track") {
			u.status = "Выберите сервер этого трека"
			return
		}
		ns["context"] = x.Group + ":" + string(x.ID)
		if entitySeed(ny["context"]) {
			delete(ny, "context")
		}
	} else if music.IsZvuk(x.ID) {
		id := strings.TrimPrefix(string(x.ID), "zvuk-")
		kind := map[string]string{"track": "TRACK", "artist": "ARTIST", "album": "RELEASE", "playlist": "PLAYLIST"}[x.Group]
		if kind == "" {
			return
		}
		nz["context"] = "zvuk:radio:" + kind + ":" + id
		if entitySeed(ny["context"]) {
			delete(ny, "context")
		}
	} else {
		ny["context"] = x.Group + ":" + string(x.ID)
	}
	u.disc.prefs.ServerSeeds = ns
	u.disc.prefs.Seeds, u.disc.prefs.ZvukSeeds = ny, nz
	if e := u.saveServicePreferences(u.disc.prefs); e != nil {
		u.disc.prefs.ServerSeeds = server
		u.disc.prefs.Seeds, u.disc.prefs.ZvukSeeds = y, z
		u.status = e.Error()
		return
	}
	u.feedback("skip")
	u.cancelWaveRefresh()
	u.cancelWaveContinuation()
	u.closeMenu()
	u.shell.tab = "wave"
	u.section = sectionWave
	u.loadWave(true)
	u.page = "tracks"
	u.viewWave = true
	u.status = "Загружаем волну: " + x.Name
}
func entitySeed(s string) bool {
	for _, prefix := range []string{"track:", "artist:", "album:", "playlist:"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}
