package subsonic

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"yago/internal/music"
)

// Submission is separate from now-playing. Never retry a potentially
// accepted submission after an ambiguous transport error.
func (c *Client) Scrobble(ctx context.Context, id music.ID, started time.Time, submission bool) error {
	raw, err := c.raw(id)
	if err != nil {
		return err
	}
	q := url.Values{"id": {raw}, "submission": {strconv.FormatBool(submission)}}
	if submission && !started.IsZero() {
		q.Set("time", strconv.FormatInt(started.UnixMilli(), 10))
	}
	_, err = c.post(ctx, "scrobble", q)
	return err
}

func (c *Client) SetRating(ctx context.Context, id music.ID, stars int) error {
	if stars < 0 || stars > 5 {
		return errUnsupported
	}
	raw, err := c.raw(id)
	if err != nil {
		return err
	}
	_, err = c.post(ctx, "setRating", url.Values{"id": {raw}, "rating": {strconv.Itoa(stars)}})
	return err
}
