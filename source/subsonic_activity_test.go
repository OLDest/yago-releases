package main

import (
	"encoding/json"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"image"
	"slices"
	"strconv"
	"testing"
	"time"

	"yago/internal/music"
	"yago/internal/store"
)

func TestServerGenrePopupOnlyBindsVisibleRows(t *testing.T) {
	u := &UI{theme: newUITheme(), services: servicesUI{enabled: true, mode: "all"}}
	options := make([]music.WaveOption, 512)
	for i := range options {
		name := "Genre " + strconv.Itoa(i)
		options[i] = music.WaveOption{Group: "subsonic/serverGenre", Name: name, Seed: "subsonic:genre:" + name}
	}
	u.optionsMenu(options)
	u.waveGroupMenu(options[0].Group)
	var router input.Router
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(320, 480))}
	draw := func() {
		ops.Reset()
		u.waveGroupDropdown(gtx, layout.Dimensions{Size: image.Pt(200, 44)}, options[0].Group, 50, 240)
		router.Frame(&ops)
	}
	draw()
	count := len(u.disc.waveChoiceClicks)
	if count != 6 || u.disc.waveChoiceStart != 0 {
		t.Fatal("unexpected live row count", count)
	}
	u.disc.wavePopupPage = 1
	draw()
	if u.disc.waveChoiceStart != count || u.disc.waveChoices[u.disc.waveChoiceStart].Seed != options[count].Seed {
		t.Fatal("page offset")
	}
	u.disc.wavePopupPage = 999
	draw()
	if u.disc.waveChoiceStart+len(u.disc.waveChoiceClicks) != len(options) {
		t.Fatal("last page")
	}
	u.closeWaveDropdown()
	if u.disc.waveChoiceClicks != nil || u.disc.waveChoices != nil {
		t.Fatal("retained popup")
	}
}

func TestServerListeningCountsMusicOnce(t *testing.T) {
	var s serverListening
	start := time.Unix(123456, 0)
	for _, step := range []struct {
		at, pos                 int
		playing, notify, submit bool
	}{
		{0, 0, false, false, false}, {1, 0, true, true, false}, {11, 10, true, false, false},
		{12, 99, true, false, false}, {13, 60, true, false, false}, {14, 61, false, false, false},
		{100, 61, true, false, false}, {139, 100, true, false, false},
		{140, 101, true, false, true}, {141, 102, true, false, false},
	} {
		a, b := s.count(start.Add(time.Duration(step.at)*time.Second), float64(step.pos), 100, step.playing)
		if a != step.notify || b != step.submit {
			t.Fatalf("at %d, got %t %t after %v seconds", step.at, a, b, s.played)
		}
	}
	if s.played != 51 || s.started != start.Add(time.Second) {
		t.Fatal(s)
	}
	s = serverListening{played: 239}
	if first, submitted := s.count(start, 750, 1200, true); !first || submitted {
		t.Fatal("early submission")
	}
	if _, submitted := s.count(start.Add(time.Second), 751, 1200, true); !submitted {
		t.Fatal("four minute cap")
	}
	s = serverListening{played: 240, submitted: true}
	if first, submitted := s.count(start, 751, 1200, true); !first || submitted {
		t.Fatal("duplicate after restore")
	}
}

func TestServerProfilesMixAndIsolate(t *testing.T) {
	old := stateDir
	stateDir = t.TempDir()
	t.Cleanup(func() { stateDir = old })
	a := serverCredentials{"https://example.org/home", "user", "temporary"}
	b := serverCredentials{"https://example.org/work", "user", "temporary"}
	single, api, err := decodeServerProfiles(b.token(), "")
	if err != nil || len(single) != 1 || single[0].api != api {
		t.Fatal("legacy credentials")
	}
	selected := single[0].client().Identity().UID
	raw, err := json.Marshal([]serverProfile{{serverCredentials: a}, {serverCredentials: b}})
	if err != nil {
		t.Fatal(err)
	}
	profiles, active, err := decodeServerProfiles(music.Token{Service: "subsonic", Access: string(raw)}, selected)
	if err != nil || len(profiles) != 2 || active != profiles[1].api {
		t.Fatal("wrong restored profile")
	}
	u := &UI{ctx: t.Context(), services: servicesUI{enabled: true, mode: "all", servers: profiles}}
	u.selectServer(active)
	u.updateServerGroup()
	first, second := profiles[0].client(), profiles[1].client()
	uid := first.Identity().UID
	ta, tb := uid+"-MQ", selected+"-MQ"
	if u.serverForID(ta) != first || u.serverForID(tb) != second || u.historyOwner(ta) != uid || u.historyOwner(tb) != selected || len(u.historyOwners()) != 2 {
		t.Fatal("server ID collision")
	}
	if u.visibleServerAPI() != u.services.serverGroup || u.services.serverGroup == nil {
		t.Fatal("missing all sources")
	}
	for _, id := range []music.ID{uid, selected} {
		if err := store.SavePreferences(stateDir, store.Preferences{Owner: id, ServerSeeds: map[string]string{"serverGenre": "subsonic:genre:Rock"}}); err != nil {
			t.Fatal(err)
		}
	}
	p := store.Preferences{Owner: "all", Tracks: map[music.ID]bool{ta: true, tb: true}, ServerSeeds: map[string]string{"years": "subsonic:years:1990-1999"}}
	if err := u.saveServicePreferences(p); err != nil {
		t.Fatal(err)
	}
	for _, id := range []music.ID{uid, selected} {
		v, e := store.LoadPreferences(stateDir, id)
		if e != nil || len(v.Tracks) != 1 || !v.Tracks[id+"-MQ"] || v.ServerSeeds["serverGenre"] != "subsonic:genre:Rock" {
			t.Fatalf("profile settings overwritten %v %v", v, e)
		}
	}
	v, e := u.loadServicePreferences("all")
	if e != nil || len(v.Tracks) != 2 || v.ServerSeeds["years"] != p.ServerSeeds["years"] {
		t.Fatal("combined settings", e)
	}
	u.disc.prefs = v
	if !slices.Contains(u.waveSeeds(), v.ServerSeeds["years"]) {
		t.Fatal("missing mixed filters", u.waveSeeds())
	}
	v.ServerSeeds["context"] = "track:" + string(ta)
	if !slices.Equal(u.waveSeeds(), []string{v.ServerSeeds["context"]}) {
		t.Fatal("entity should stay on its own server", u.waveSeeds())
	}
	u.services.mode = "subsonic"
	if u.visibleServerAPI() != active || slices.Contains(u.waveSeeds(), v.ServerSeeds["context"]) {
		t.Fatal("leaked foreign source")
	}
}

func TestServerRatingUpdateUsesScopedIDs(t *testing.T) {
	a := music.Track{ID: "subsonic-0123456789abcdef-MQ"}
	b := music.Track{ID: "subsonic-1123456789abcdef-MQ"}
	u := &UI{current: a, tracks: []music.Track{a, b}, queue: []music.Track{a}, waveTracks: []music.Track{a}}
	u.disc.pendingID = 3
	u.serverRatingReady(event{featureID: 2, feedbackTrack: a.ID, serverRating: 1})
	if u.current.UserRating != 0 {
		t.Fatal("stale update")
	}
	u.serverRatingReady(event{featureID: 3, feedbackTrack: a.ID, serverRating: 4})
	if u.current.UserRating != 4 || u.tracks[0].UserRating != 4 || u.queue[0].UserRating != 4 || u.waveTracks[0].UserRating != 4 || u.tracks[1].UserRating != 0 {
		t.Fatal("rating on unrelated server")
	}
}
