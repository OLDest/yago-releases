//go:build !darwin

package nowplaying

func platformStart() error { return nil }

func platformPublish(t Track, playing bool, position float64) {}

func platformSetArtwork(data []byte) {}
