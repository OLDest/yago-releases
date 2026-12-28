package audio

import (
	"context"
	"math"
	"time"

	"github.com/ebitengine/oto/v3"
)

const Crossfade = 2 * time.Second

type preparedTrack struct {
	serial       uint64
	key          string
	root         context.Context
	cancel       context.CancelFunc
	decodeCancel context.CancelFunc
	spool        *Spool
	ready        ready
}

func retirePlayer(p *oto.Player) {
	if p == nil {
		return
	}
	// Close is deliberately a no-op in Oto >=3.4. Cancel the source context
	// before calling this helper so a blocked network read can finish.
	p.PauseAndStopReading()
	p.Reset()
}

func (t *preparedTrack) close() {
	if t == nil {
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	if t.decodeCancel != nil {
		t.decodeCancel()
	}
	retirePlayer(t.ready.p)
	if t.spool != nil {
		t.spool.Close()
	}
}

func (p *Player) Preload(key string, resolve func(context.Context) (string, error), path, hash string) {
	p.send(command{kind: "preload", key: key, url: resolve, filePath: path, fileSHA256: hash})
}
func (p *Player) ClearPreload() { p.send(command{kind: "clear-preload"}) }
func (p *Player) PlayQueuedAt(key string, resolve func(context.Context) (string, error), path, hash string, seconds float64, paused bool, fadeFor time.Duration) uint64 {
	return p.play(command{key: key, url: resolve, filePath: path, fileSHA256: hash, seconds: seconds, paused: paused, fadeFor: fadeFor})
}

func fadeVolumes(volume, fraction float64) (old, next float64) {
	fraction = math.Max(0, math.Min(1, fraction))
	gain := volume * volume
	return gain * (1 - fraction), gain * fraction
}
