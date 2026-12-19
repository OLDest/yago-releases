package offline

import (
	"os"
	"testing"
	"yago/internal/music"
)

// TestDeletePlaylistKeepsSharedAudio checks ownership across two custom playlists and the default collection.
func TestDeletePlaylistKeepsSharedAudio(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	savedFixture(t, l, "shared")
	a, err := l.Create("First")
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.Create("Second")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Link(a, "shared"); err != nil {
		t.Fatal(err)
	}
	if err = l.Link(b, "shared"); err != nil {
		t.Fatal(err)
	}
	if err = l.Remove(DefaultID, "shared"); err != nil {
		t.Fatal(err)
	}
	path, _, err := l.Resolve("shared")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.DeletePlaylist(a); err != nil {
		t.Fatal(err)
	}
	if _, _, err = l.Resolve("shared"); err != nil {
		t.Fatal("Shared audio was deleted", err)
	}
	if err = l.DeletePlaylist(b); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("Unreferenced audio remains", err)
	}
	if err = l.DeletePlaylist(DefaultID); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(l.dir)
	if err != nil {
		t.Fatal(err)
	}
	if summaries := reopened.Summaries(); len(summaries) != 1 || summaries[0].ID != DefaultID || summaries[0].Count != 0 {
		t.Fatal(summaries)
	}
}

// TestBudgetEvictsLeastRecentlyPlayed verifies that current audio is protected and the persisted budget is respected.
func TestBudgetEvictsLeastRecentlyPlayed(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	savedFixture(t, l, "old")
	savedFixture(t, l, "recent")
	saved := savedFixture(t, l, "current")
	x := l.data.Tracks["old"]
	x.LastPlayed = 1
	l.data.Tracks["old"] = x
	x = l.data.Tracks["recent"]
	x.LastPlayed = 100
	l.data.Tracks["recent"] = x
	l.Protect("current")
	if err = l.SetLimit(2 * saved.Size); err != nil {
		t.Fatal(err)
	}
	if _, _, err = l.Resolve("old"); !os.IsNotExist(err) {
		t.Fatal("Oldest audio not evicted", err)
	}
	for _, id := range []music.ID{"recent", "current"} {
		if _, _, err = l.Resolve(id); err != nil {
			t.Fatal(id, err)
		}
	}
	reopened, err := Open(l.dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Limit() != 2*saved.Size || len(reopened.Tracks(DefaultID)) != 2 {
		t.Fatal("Budget/memberships not persisted")
	}
}

// TestBudgetCannotEvictProtectedTracks checks that a failed budget change leaves both metadata and files intact.
func TestBudgetCannotEvictProtectedTracks(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saved := savedFixture(t, l, "one")
	savedFixture(t, l, "two")
	l.Protect("one", "two")
	if err = l.SetLimit(saved.Size); err == nil {
		t.Fatal("Protected audio must block eviction")
	}
	if l.Limit() != 0 {
		t.Fatal("Failed budget change was retained")
	}
	reopened, err := Open(l.dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Limit() != 0 || len(reopened.Tracks(DefaultID)) != 2 {
		t.Fatal("Failed budget change modified disk metadata")
	}
}
