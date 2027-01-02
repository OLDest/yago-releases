//go:build windows || android

package main

import (
	"testing"
	"yago/internal/music"
	"yago/internal/store"
)

func TestMTSProfileAndAuto(t *testing.T) {
	u := &UI{}
	u.services.enabled = true
	u.accountsMenu()
	check := func(action, label string) {
		t.Helper()
		for _, e := range u.disc.entries {
			if e.Action == action && e.Label == label {
				return
			}
		}
		t.Fatal("missing account choice", label)
	}
	check("mts-catalog", "Подключить МТС Музыку")
	u.mts.client = &mtsPlaybackProbe{}
	u.mts.account.UID = "mts-42"
	u.accountsMenu()
	check("logout-mts", "Отключить МТС Музыку")
	u.services.mode = "mts"
	if u.waveSourceName() != "МТС Музыка" {
		t.Fatal("incorrect wave label")
	}
	target := autoTarget{Kind: "playlist", Owner: "mts-42", ID: "mts-9", Track: "mts-1"}
	if v, e := autoDecode(autoID(target)); e != nil || v != target {
		t.Fatal(v, e)
	}
	for _, id := range []music.ID{"1", "mts-0", "mts-../2"} {
		target.Track = id
		if _, e := autoDecode(autoID(target)); e == nil {
			t.Fatal("accepted foreign item", id)
		}
	}
}
func TestMTSMixedAndOfflineCheckpoint(t *testing.T) {
	p := store.Playback{Version: 1, Owner: "all-abc", Order: []int{0, 1}, Queue: []music.Track{{ID: "mts-1"}, {ID: "1"}}, Wave: true, Session: "mixed-wave:{}"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []music.ID{"1", "mts-1"} {
		p.Owner = owner
		if p.Validate() == nil {
			t.Fatal("mixed queue accepted under single profile", owner)
		}
	}
	p.Owner, p.Offline, p.Wave, p.Session = "__offline__", true, false, ""
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Queue[0].LocalURI = "file:///not-an-offline-track"
	if p.Validate() == nil {
		t.Fatal("untrusted path accepted")
	}
}
