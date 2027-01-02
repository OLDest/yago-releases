//go:build windows || (linux && !android)

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"yago/internal/audio"
	"yago/internal/music"
)

const (
	maxDeviceTracks = 2000
	maxDeviceDirs   = 1024
)

// Keep the current list and playback intact until the selected folder is ready.
func (u *UI) openDesktopMusic(choose bool) {
	u.rememberNavigation()
	u.closeMenu()
	if u.libraryCancel != nil {
		u.libraryCancel()
	}
	ctx, cancel := context.WithCancel(u.ctx)
	u.libraryCancel = cancel
	u.gen++
	u.busy, u.deviceScanning = true, true
	u.status = "Открываем папку с музыкой…"
	go func(gen uint64, dir string) {
		defer cancel()
		e := readDesktopMusic(ctx, dir, choose, chooseDesktopMusicFolder)
		if ctx.Err() == nil {
			e.gen = gen
			u.emit(e)
		}
	}(u.gen, stateDir)
}

func readDesktopMusic(ctx context.Context, state string, choose bool, picker func(context.Context) (string, error)) event {
	if !choose {
		// Reopen the chooser if a removable drive is missing or access changed.
		if b, err := os.ReadFile(filepath.Join(state, "device-folder")); err == nil && filepath.IsAbs(string(b)) {
			if e := scanDeviceFolder(ctx, string(b)); e.err == nil || ctx.Err() != nil {
				return e
			}
		}
	}
	path, err := picker(ctx)
	if err != nil {
		return event{kind: "device-music-cancel", message: err.Error()}
	}
	if path == "" {
		return event{kind: "device-music-cancel", message: "Выбор папки отменён"}
	}
	e := scanDeviceFolder(ctx, path)
	if e.err == nil {
		e.deviceFolder = path // persist only after the UI accepts the current generation
	}
	return e
}

// Only one directory and one audio file are open at a time. ReadDir in batches
// avoids allocating a slice for every file on a drive before applying limits.
func scanDeviceFolder(ctx context.Context, root string) event {
	out := event{kind: "device-music"}
	if !filepath.IsAbs(root) {
		out.err = os.ErrInvalid
		return out
	}
	dirs := []string{filepath.Clean(root)}
	skipped, limited := 0, false
	for i := 0; i < len(dirs); i++ {
		if out.err = ctx.Err(); out.err != nil {
			return out
		}
		dir, err := os.Open(dirs[i])
		if err != nil {
			if i == 0 {
				out.err = err
				return out
			}
			skipped++
			continue
		}
		for {
			entries, readErr := dir.ReadDir(64)
			for _, entry := range entries {
				if ctx.Err() != nil {
					dir.Close()
					out.err = ctx.Err()
					return out
				}
				if entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				if entry.IsDir() {
					if len(dirs) < maxDeviceDirs {
						dirs = append(dirs, filepath.Join(dirs[i], entry.Name()))
					} else {
						limited = true
					}
					continue
				}
				ext := filepath.Ext(entry.Name())
				if !entry.Type().IsRegular() || !(strings.EqualFold(ext, ".mp3") || strings.EqualFold(ext, ".flac")) {
					continue
				}
				path := filepath.Join(dirs[i], entry.Name())
				if t, ok := readDeviceTrack(path); ok {
					out.tracks = append(out.tracks, t)
				} else {
					skipped++
				}
				if len(out.tracks) == maxDeviceTracks {
					limited = true
					break
				}
			}
			if readErr != nil && readErr != io.EOF {
				if i == 0 {
					dir.Close()
					out.err = readErr
					return out
				}
				skipped++
			}
			if readErr != nil || len(out.tracks) == maxDeviceTracks {
				break
			}
		}
		dir.Close()
		if len(out.tracks) == maxDeviceTracks {
			break
		}
	}
	slices.SortFunc(out.tracks, func(a, b music.Track) int { return strings.Compare(a.LocalURI, b.LocalURI) })
	out.message = deviceSummary(len(out.tracks), limited, skipped)
	return out
}

func readDeviceTrack(path string) (music.Track, bool) {
	// OS paths must survive the JSON playback checkpoint unchanged.
	if !utf8.ValidString(path) || len(path) > 4096 {
		return music.Track{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return music.Track{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > audio.MaxTrackBytes {
		return music.Track{}, false
	}
	title, artist, ms := audio.DesktopMetadata(f, info.Size())
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if artist == "" {
		artist = filepath.Base(filepath.Dir(path))
	}
	return music.Track{
		ID: music.ID(fmt.Sprintf("local-%x", sha256.Sum256([]byte(path)))), LocalURI: path,
		Title: title, Artists: []music.Named{{Name: artist}}, DurationMS: ms,
	}, true
}
