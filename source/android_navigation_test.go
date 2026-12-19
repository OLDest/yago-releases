package main

import (
	"testing"
	"yago/internal/music"
)

// TestBackRestoresLibraryDestination covers library cards layered over the previous track page.
func TestBackRestoresLibraryDestination(t *testing.T) {
	u := &UI{page: "tracks", title: "Wave"}
	u.navigationEnabled = true
	u.shell.tab = "library"
	u.libraryMenu()
	u.navigateInterface("library")
	u.rememberNavigation()
	u.page, u.title = "offline-tracks", "Downloads"
	u.navigateBack()
	if u.disc.menu != "library" || u.shell.tab != "library" {
		t.Fatal("Back skipped library cards", u.disc.menu, u.shell.tab)
	}
}

// TestBackRestoresDiscoveryRowsWithoutPlaybackChanges covers returning to mixed search results while music keeps its queue.
func TestBackRestoresDiscoveryRowsWithoutPlaybackChanges(t *testing.T) {
	u := &UI{page: "discovery", title: "Search", queue: []music.Track{{ID: "playing"}}, current: music.Track{ID: "playing"}, index: 0}
	u.navigationEnabled = true
	u.shell.tab = "search"
	u.disc.result = music.SearchPage{Tracks: []music.Track{{ID: "song"}}, Albums: []music.Album{{ID: "album"}}}
	u.tracks = u.disc.result.Tracks
	u.rememberNavigation()
	u.page, u.title = "tracks", "Album"
	u.setTracks([]music.Track{{ID: "other"}})
	u.navigateBack()
	if u.page != "discovery" || u.title != "Search" || len(u.rows) != 2 {
		t.Fatal(u.page, u.title, len(u.rows))
	}
	if len(u.queue) != 1 || u.queue[0].ID != "playing" || u.current.ID != "playing" || u.index != 0 {
		t.Fatal("Back altered playback")
	}
}

// TestBackCollapsesPlayerBeforeReturningContent preserves the previous screen until the next Back press.
func TestBackCollapsesPlayerBeforeReturningContent(t *testing.T) {
	u := &UI{page: "tracks", title: "Previous"}
	u.navigationEnabled = true
	u.rememberNavigation()
	u.page, u.title = "offline-tracks", "Downloads"
	u.shell.expanded = true
	u.navigateBack()
	if u.shell.expanded || u.page != "offline-tracks" || len(u.navigation) != 1 {
		t.Fatal("Back skipped the expanded player")
	}
	u.navigateBack()
	if u.page != "tracks" || u.title != "Previous" {
		t.Fatal("Previous content was not restored")
	}
}

// TestBackFromRestoredOfflineDoesNotRecreateHistory covers a restored screen with no navigation history.
func TestBackFromRestoredOfflineDoesNotRecreateHistory(t *testing.T) {
	u := &UI{page: "offline-tracks", title: "Restored"}
	u.navigationEnabled = true
	u.navigateBack()
	if u.page != "offline" || len(u.navigation) != 0 {
		t.Fatal("Back recreated a forward entry", u.page, len(u.navigation))
	}
	u.navigateBack()
	if u.page != "home" || len(u.navigation) != 0 {
		t.Fatal("Back did not leave the downloaded library")
	}
}
