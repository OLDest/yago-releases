package main

import (
	"context"
	"image"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"yago/internal/audio"
	"yago/internal/music"
)

func TestHeadUnitBottomTabs(t *testing.T) {
	u := &UI{navigationEnabled: true, theme: newUITheme(), page: "tracks", status: "Playing", current: music.Track{ID: "song", Title: "Song", DurationMS: 120000}}
	u.player = audio.New(t.TempDir(), nil)
	defer u.player.Close()
	u.setTracks([]music.Track{u.current})
	for _, size := range []image.Point{{899, 460}, {900, 460}, {1024, 600}, {1280, 720}, {1024, 320}} {
		for _, scale := range []float32{1, 1.5, 2} {
			if float32(size.Y)/scale < 240 {
				continue
			}
			for i, button := range []*widget.Clickable{&u.wave, &u.shell.search, &u.shell.library, &u.shell.profile} {
				var router input.Router
				var ops op.Ops
				metric := unit.Metric{PxPerDp: scale, PxPerSp: scale}
				frame := app.FrameEvent{Size: size, Metric: metric, Insets: app.Insets{Top: 24, Bottom: 32}, Source: router.Source(), Now: time.Now()}
				gtx := app.NewContext(&ops, frame)
				u.shell.tab = "search"
				if got := u.layout(gtx).Size; got != gtx.Constraints.Max {
					t.Fatalf("%v scale %v got %v", size, scale, got)
				}
				router.Frame(&ops)
				pt := f32.Pt(float32(size.X)*(float32(i)+.5)/4, float32(size.Y-metric.Dp(32+24)))
				router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: pt}, pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: pt})
				if !button.Clicked(gtx) {
					t.Fatalf("tab %d missed at %v scale %v", i, size, scale)
				}
			}
		}
	}
	u.navigationEnabled = false
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1}}
	if !u.usePhoneLayout(gtx, 899) || u.usePhoneLayout(gtx, 900) {
		t.Fatal("desktop breakpoint changed")
	}
}

// TestInterfaceSaveUsesSelectedSong ensures an advancing queue cannot redirect a save.
func TestInterfaceSaveUsesSelectedSong(t *testing.T) {
	u := &UI{current: music.Track{ID: "playing"}, queue: []music.Track{{ID: "playing"}}, playID: 9}
	u.shell.expanded = true
	selection := []music.Track{{ID: "selected", Title: "Selected song"}}
	u.trackMenu(selection[0], true)
	u.current = music.Track{ID: "next"}
	if !u.interfaceAction(menuEntry{Action: "save-track"}) {
		t.Fatal("save action not routed")
	}
	if !u.off.picking || u.shell.expanded || len(u.off.pending) != 1 || u.off.pending[0].ID != "selected" {
		t.Fatal("save picker lost the captured selection", u.off.pending)
	}
	if u.playID != 9 || len(u.queue) != 1 || u.queue[0].ID != "playing" || u.current.ID != "next" {
		t.Fatal("opening a save picker modified playback")
	}
	u.pickOfflineSave(selection)
	selection[0].ID = "changed-list"
	if u.off.pending[0].ID != "selected" {
		t.Fatal("pending download aliases the visible list")
	}
	u.navigateInterface("wave")
	if u.off.picking || len(u.off.pending) != 0 || u.current.ID != "next" || u.playID != 9 {
		t.Fatal("leaving an unconfirmed picker failed to cancel it or changed playback")
	}
}

// TestRowDownloadKeepsItsSelection ensures the download icon never starts playback.
func TestRowDownloadKeepsItsSelection(t *testing.T) {
	u := &UI{page: "tracks", current: music.Track{ID: "playing"}, playID: 12}
	u.setTracks([]music.Track{{ID: "download", Title: "Selected download"}})
	u.off.actions[0].Click()
	var router input.Router
	var ops op.Ops
	u.offlineInputs(layout.Context{Source: router.Source(), Ops: &ops})
	if !u.off.picking || len(u.off.pending) != 1 || u.off.pending[0].ID != "download" || u.current.ID != "playing" || u.playID != 12 {
		t.Fatal("download icon lost its selection or changed playback")
	}
}

// TestTrackMenusDoNotDuplicateFeedback keeps feedback in the player and downloading on rows.
func TestTrackMenusDoNotDuplicateFeedback(t *testing.T) {
	u := &UI{current: music.Track{ID: "current"}}
	for _, row := range []bool{true, false} {
		u.trackMenu(u.current, row)
		for _, entry := range u.disc.entries {
			if entry.Action == "like" || entry.Action == "unlike" || entry.Action == "dislike" || entry.Action == "save-track" {
				t.Fatal("track menu duplicates a visible control", entry.Action)
			}
		}
	}
}

// TestDislikeIgnoresTrackChanges prevents a delayed click from rejecting the next song.
func TestDislikeIgnoresTrackChanges(t *testing.T) {
	u := &UI{current: music.Track{ID: "new-track"}}
	u.shell.dislikeTrackID = "previous-track"
	u.shell.dislike.Click()
	u.interfaceInputs(layout.Context{})
	if u.status != "" || u.disc.pending || len(u.disc.prefs.Tracks) != 0 {
		t.Fatal("delayed dislike affected another track")
	}
}

// TestInterfaceNavigationPreservesQueue verifies profile and library do not replace music.
func TestInterfaceNavigationPreservesQueue(t *testing.T) {
	u := &UI{current: music.Track{ID: "playing"}, queue: []music.Track{{ID: "playing"}}, playID: 7}
	for _, open := range []func(){u.profileMenu, u.libraryMenu} {
		open()
		if u.playID != 7 || u.current.ID != "playing" || len(u.queue) != 1 || u.queue[0].ID != "playing" {
			t.Fatal("navigation changed the playback queue")
		}
	}
}

// TestInterfaceResponsiveLayouts checks narrow phones, landscape and desktop without user state.
func TestInterfaceResponsiveLayouts(t *testing.T) {
	u := &UI{ctx: context.Background(), theme: newUITheme(), title: "Общая волна", page: "tracks", current: music.Track{ID: "song", Title: "Длинное название композиции", Artists: []music.Named{{Name: "Исполнитель"}}, DurationMS: 180000}}
	u.player = audio.New(t.TempDir(), nil)
	defer u.player.Close()
	u.setTracks([]music.Track{u.current, {ID: "other", Title: "Другая песня"}})
	for _, size := range []image.Point{image.Pt(320, 480), image.Pt(380, 820), image.Pt(800, 480), image.Pt(1080, 740)} {
		for _, mode := range []string{"wave", "search", "library", "profile", "expanded"} {
			u.closeMenu()
			u.shell.tab, u.shell.expanded = mode, mode == "expanded"
			switch mode {
			case "library":
				u.libraryMenu()
			case "profile":
				u.profileMenu()
			}
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
			d := u.layout(gtx)
			if d.Size.X > size.X || d.Size.Y > size.Y || d.Size.X < 0 || d.Size.Y < 0 {
				t.Fatalf("%s at %v exceeds screen: %v", mode, size, d.Size)
			}
		}
	}
}
