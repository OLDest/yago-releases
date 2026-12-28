package offline

import (
	"context"
	"testing"

	"yago/internal/music"
)

// TestCancelAutomaticKeepsManualRequests covers switching autosave off while downloads share the queue.
func TestCancelAutomaticKeepsManualRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager := &Manager{ctx: context.Background(), activeCancel: cancel,
		current: &Job{Track: music.Track{ID: "active"}, Playlist: DefaultID, Automatic: true}}
	queue := []Job{
		{Track: music.Track{ID: "automatic"}, Automatic: true},
		{Track: music.Track{ID: "requested"}, Automatic: true},
	}
	if n, err := manager.Enqueue(queue); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	queue[1].Automatic = false
	if n, err := manager.Enqueue(queue[1:]); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	manager.CancelAutomatic()
	if ctx.Err() != context.Canceled {
		t.Fatal("active automatic download kept running")
	}
	if len(manager.jobs) != 1 || manager.jobs[0].Track.ID != "requested" || manager.jobs[0].Automatic {
		t.Fatal("manual request did not survive disabling automatic downloads")
	}
	if n, err := manager.Enqueue([]Job{{Track: music.Track{ID: "active"}}}); n != 1 || err != nil {
		t.Fatal("a canceled automatic download must not swallow a manual request", n, err)
	}
}
