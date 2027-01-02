package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"yago/internal/audio"
	"yago/internal/mts"
	"yago/internal/music"
	"yago/internal/store"
)

type mtsRequest struct {
	id music.ID
	q  music.Quality
}

type mtsPlaybackProbe struct {
	*mts.Client
	requests chan mtsRequest
	url      string
}

func (c *mtsPlaybackProbe) Stream(ctx context.Context, t music.Track, q music.Quality) (music.StreamInfo, error) {
	c.requests <- mtsRequest{t.ID, q}
	if c.url == "" {
		<-ctx.Done()
		return music.StreamInfo{}, ctx.Err()
	}
	return music.StreamInfo{URL: c.url, Codec: "mp3", Bitrate: int(q)}, nil
}

func (c *mtsPlaybackProbe) expect(t *testing.T, id music.ID, q music.Quality) {
	t.Helper()
	select {
	case got := <-c.requests:
		if got != (mtsRequest{id, q}) {
			t.Fatal("unexpected resolver request", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing MTS request", id)
	}
}

func mtsPlaybackUI(t *testing.T, url string) (*UI, *mtsPlaybackProbe) {
	t.Helper()
	u := demoPlaybackUI(t)
	u.ctx, u.events, u.shuffled = t.Context(), make(chan event, 16), false
	u.account.UID = "42"
	u.api = &music.API{}
	u.services.enabled, u.services.yandex = true, u.api
	c := &mtsPlaybackProbe{Client: mts.New(""), requests: make(chan mtsRequest, 8), url: url}
	u.mts.client, u.mts.account.UID = c, "mts-42"
	return u, c
}

func clickMTSRow(t *testing.T, u *UI, index int) {
	t.Helper()
	u.openMTS()
	p := u.mts.panel
	u.finishMTS(&mtsResult{panel: p, page: mtsPage{action: "search", page: 2, query: "пример", more: true, tracks: []music.Track{
		{ID: "mts-11", Title: "Один", DurationMS: 4000}, {ID: "mts-22", Title: "Два", DurationMS: 4000},
	}}})
	p.rows[index].Click()
	var router input.Router
	u.update(layout.Context{Source: router.Source()})
	if u.mts.panel != nil || u.index != index || u.current.ID != p.data.tracks[index].ID || u.playID == 0 || demo || u.isWave || u.queueOffline || len(u.queue) != 2 {
		t.Fatal("MTS click did not start the selected queue", u.status)
	}
}

func TestMTSClickPlaybackAndSignOut(t *testing.T) {
	withPlaybackDemo(t)
	u, c := mtsPlaybackUI(t, "")
	api := u.api
	u.viewWave, u.queueOffline = true, true
	u.mts.sessionOnly = true
	clickMTSRow(t, u, 0)
	c.expect(t, "mts-11", music.Normal)
	if u.api != api || u.account.UID != "42" || u.trackPlaybackAPI(u.current.ID) != nil || u.historyOwner(u.current.ID) != "mts-42" ||
		u.offlineJob(u.current, "offline").Resolve == nil || !supportsFeedback(u.current.ID) || len(u.off.actions) != len(u.tracks) {
		t.Fatal("MTS reached a different provider")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = u.offlineJob(u.current, "offline").Resolve(ctx, u.current, music.Normal)
	c.expect(t, "mts-11", music.Normal)
	u.prepareNext(audio.Snapshot{ID: u.playID, Playing: true})
	c.expect(t, "mts-22", music.Normal)
	u.actionsMenu()
	if len(u.disc.entries) < 4 || u.disc.entries[0].Action != "mts-catalog" || u.disc.entries[len(u.disc.entries)-2].Action != "quality-high" {
		t.Fatal("incorrect MTS actions", u.disc.entries)
	}
	u.api = nil
	u.menuAction(u.disc.entries[len(u.disc.entries)-2])
	c.expect(t, "mts-11", music.High)
	u.openMTS()
	p := u.mts.panel
	if p.data.page != 2 || p.field.Text() != "пример" || !p.data.more || len(p.rows) != 2 {
		t.Fatal("lost MTS results while playing")
	}
	u.navigation = []navigationSnapshot{{tracks: u.tracks}, {page: "home"}}
	u.finishMTS(&mtsResult{panel: p, page: mtsPage{action: "logout"}})
	if u.serviceActive || u.current.ID != "" || len(u.tracks)+len(u.queue) != 0 || u.qualitySwitching || len(u.navigation) != 1 || u.navigation[0].page != "home" {
		t.Fatal("MTS session still active")
	}
	u.api = api
	if u.streamProvider("mts-11") != nil || u.streamProvider("11") != api {
		t.Fatal("wrong profile after MTS logout")
	}
	if _, err := store.LoadPlayback(stateDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checkpoint survived MTS logout", err)
	}
}

func TestMTSRestoreRequiresSameAccount(t *testing.T) {
	withPlaybackDemo(t)
	u, c := mtsPlaybackUI(t, "")
	clickMTSRow(t, u, 1)
	c.expect(t, "mts-22", music.Normal)
	p, err := store.LoadPlayback(stateDir)
	if err != nil || p.Owner != "mts-42" || p.Index != 1 || p.Demo || p.Offline {
		t.Fatal("wrong playback checkpoint", p.Owner, err)
	}
	v, client := mtsPlaybackUI(t, "")
	v.pendingPlayback = &p
	v.mts.client = nil
	v.restorePlayback()
	if v.pendingPlayback == nil || v.playID != 0 {
		t.Fatal("restored through primary profile")
	}
	v.mts.client, v.mts.account.UID = client, "mts-43"
	v.restorePlayback()
	if v.playID != 0 || v.pendingPlayback != nil {
		t.Fatal("restored as another MTS account")
	}
	v.mts.account.UID = "mts-42"
	v.initPlaybackRestore()
	client.expect(t, "mts-22", music.Normal)
	if v.current.ID != "mts-22" || v.title != "МТС Музыка" || v.api != v.services.yandex {
		t.Fatal("incorrect restored view")
	}
	p.Queue[0].ID = "123"
	if p.Validate() == nil {
		t.Fatal("mixed checkpoint accepted")
	}
	p.Owner = "42"
	if p.Validate() == nil {
		t.Fatal("foreign owner accepted")
	}
}

func TestMTSNativeAudioFixture(t *testing.T) {
	withPlaybackDemo(t)
	url, _ := playbackFixture(t)
	u, c := mtsPlaybackUI(t, url)
	u.api, u.services.yandex = nil, nil
	clickMTSRow(t, u, 0)
	c.expect(t, "mts-11", music.Normal)
	audioReady(t, u.player, func(s audio.Snapshot) bool { return s.ID == u.playID && s.Playing })
	u.seekTo(1)
	audioReady(t, u.player, func(s audio.Snapshot) bool { return s.ID == u.playID && s.Playing && s.Position >= 1 })
	u.advance(false)
	audioReady(t, u.player, func(s audio.Snapshot) bool { return s.ID == u.playID && s.Playing && u.current.ID == "mts-22" })
}

func TestMTSOfflineStartupAndLogoutAfterProfileSwitch(t *testing.T) {
	withPlaybackDemo(t)
	demo = false
	p := store.Playback{Version: 1, Owner: "mts-42", Queue: []music.Track{{ID: "mts-11"}}, Order: []int{0}, Playing: true}
	if err := store.SavePlayback(stateDir, p); err != nil {
		t.Fatal(err)
	}
	u := &UI{pendingPlayback: &p}
	u.offlineAuto.enabled = true
	u.handle(event{kind: "offline-connectivity", message: "offline"})
	if u.offlineAuto.persisting || u.pendingPlayback != &p {
		t.Fatal("MTS playback was moved into another account's offline queue")
	}
	u.pendingPlayback = nil
	u.detachMTS()
	if _, err := store.LoadPlayback(stateDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphaned MTS checkpoint after logout", err)
	}
	p.Owner, p.Queue[0].ID = "42", "11"
	if err := store.SavePlayback(stateDir, p); err != nil {
		t.Fatal(err)
	}
	u.detachMTS()
	if saved, err := store.LoadPlayback(stateDir); err != nil || saved.Owner != "42" {
		t.Fatal("unrelated queue removed", err)
	}
}
