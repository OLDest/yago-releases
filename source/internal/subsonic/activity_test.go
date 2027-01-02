package subsonic

import (
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestActivitySendsOnlyOwnedTrackAndValidRating(t *testing.T) {
	var n atomic.Int32
	c := fixture(t, func(action string, q url.Values) string {
		if q.Get("id") != "same" {
			t.Error("raw ID")
		}
		switch n.Add(1) {
		case 1:
			if action != "scrobble" || q.Get("submission") != "false" || q.Has("time") {
				t.Error("now playing")
			}
		case 2:
			if action != "scrobble" || q.Get("submission") != "true" || q.Get("time") != "1234567890123" {
				t.Error("play submission")
			}
		case 3:
			if action != "setRating" || q.Get("rating") != "5" {
				t.Error("rating")
			}
		case 4:
			if action != "setRating" || q.Get("rating") != "0" {
				t.Error("clear")
			}
		default:
			t.Error("unexpected request")
		}
		return ""
	})
	ctx := t.Context()
	start := time.UnixMilli(1234567890123)
	id := c.id("same")
	for _, submit := range []bool{false, true} {
		if err := c.Scrobble(ctx, id, start, submit); err != nil {
			t.Fatal(err)
		}
	}
	for _, rating := range []int{5, 0} {
		if err := c.SetRating(ctx, id, rating); err != nil {
			t.Fatal(err)
		}
	}
	if c.SetRating(ctx, id, 6) == nil || c.SetRating(ctx, id, -1) == nil || c.SetRating(ctx, "other", 4) == nil || c.Scrobble(ctx, "other", start, true) == nil || n.Load() != 4 {
		t.Fatal("invalid request sent")
	}
}
