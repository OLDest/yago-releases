package music

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
)

const mixedWavePrefix = "mixed-wave:"
const ExcludeZvukWave = "service:exclude:zvuk"

type mixedWaveState struct {
	Yandex, Zvuk WaveContext
	MTS          WaveContext `json:",omitzero"`
	Subsonic     WaveContext `json:",omitzero"`
	MusifySource string      `json:",omitempty"`
	MusifyCursor string      `json:",omitempty"`
	MusifyDone   bool        `json:",omitempty"`
}

func IsMixedWave(session string) bool { return strings.HasPrefix(session, mixedWavePrefix) }
func decodeMixedWave(session string) (mixedWaveState, error) {
	var state mixedWaveState
	if !IsMixedWave(session) {
		return state, nil
	}
	if len(session) > 4096 {
		return state, errors.New("Слишком большая сессия общей волны")
	}
	err := json.Unmarshal([]byte(strings.TrimPrefix(session, mixedWavePrefix)), &state)
	return state, err
}

// General waves combine providers. An entity radio can only query the source
// which owns that entity, even if another provider has an object with the same ID.
func (s *Services) waveProviders(seeds []string) ([4]*API, *API, error) {
	apis := [4]*API{s.Yandex, s.Zvuk, s.Subsonic, s.MTS}
	entity := -1
	for _, seed := range seeds {
		kind, id, _ := strings.Cut(seed, ":")
		entitySeed := kind == "track" || kind == "artist" || kind == "album" || kind == "playlist"
		if mtsRef(seed) && (s.MTS == nil || !entitySeed || !IsMTS(ID(id)) || subsonicRef(id)) {
			return apis, nil, errForeignObject
		}
		if seed == ExcludeZvukWave {
			apis[1] = nil
			continue
		}
		var source int
		switch {
		case strings.HasPrefix(seed, "zvuk:radio:"):
			if subsonicRef(seed) {
				return apis, nil, errForeignObject
			}
			source = 1
		case entitySeed:
			if IsMTS(ID(id)) {
				source = 3
			} else if IsSubsonic(ID(id)) {
				source = 2
			} else if id == "" || foreignToYandex(ID(id)) || subsonicRef(id) {
				return apis, nil, errForeignObject
			}
		default:
			continue
		}
		if entity != -1 && entity != source {
			return apis, nil, errForeignObject
		}
		entity = source
	}
	if entity == -1 {
		return apis, s.Musify, nil
	}
	for i := range apis {
		if i != entity {
			apis[i] = nil
		}
	}
	return apis, nil, nil
}

func (s *Services) mixedWave(ctx context.Context, session string, queue, seeds []string) (Wave, error) {
	state, err := decodeMixedWave(session)
	if err != nil {
		return Wave{}, err
	}
	// A restored queue from an older build can have a single-provider session.
	if !IsMixedWave(session) && session != "" {
		if strings.HasPrefix(session, "kion/") {
			state.MTS.Session = session
		} else if strings.HasPrefix(session, "subsonic-wave:") {
			state.Subsonic.Session = session
		} else if strings.HasPrefix(session, "zvuk-wave:") || strings.HasPrefix(session, "zvuk-radio:") {
			state.Zvuk.Session = session
		} else {
			state.Yandex.Session = session
		}
	}
	apis, charts, err := s.waveProviders(seeds)
	if err != nil {
		return Wave{}, err
	}
	previous := [4]WaveContext{state.Yandex, state.Zvuk, state.Subsonic, state.MTS}
	var result [5]Wave
	var errs [5]error
	var wg sync.WaitGroup
	if charts != nil {
		if provider, ok := charts.Backend.(*Musify); ok {
			source := provider.ChartSource()
			if state.MusifySource != source {
				state.MusifySource, state.MusifyCursor, state.MusifyDone = source, "", false
			}
			if state.MusifyDone {
				provider = nil
			}
			if provider != nil {
				wg.Add(1)
				go func() {
					defer wg.Done()
					page, next, err := provider.Client.ChartPage(ctx, source, state.MusifyCursor)
					if err == nil {
						state.MusifyDone = next == "" || next == state.MusifyCursor
						state.MusifyCursor = next
					}
					tracks := make([]Track, 0, len(page.Entries))
					for _, entry := range page.Entries {
						tracks = append(tracks, musifyTrack(entry.Song))
					}
					errs[4] = err
					for _, track := range tracks {
						result[4].Sequence = append(result[4].Sequence, struct {
							Track Track `json:"track"`
						}{Track: track})
					}
				}()
			}
		}

	}
	for i, api := range apis {
		if api == nil {
			previous[i] = WaveContext{}
			continue
		}
		wg.Add(1)
		go func(i int, api *API) {
			defer wg.Done()
			ownSeeds, ownQueue := []string{}, []string{}
			for _, seed := range seeds {
				if seed == ExcludeZvukWave || mtsRef(seed) && i != 3 {
					continue
				}
				if subsonicRef(seed) {
					if i == 2 {
						ownSeeds = append(ownSeeds, seed)
					}
				} else if i != 2 && strings.HasPrefix(seed, "zvuk:") == (i == 1) {
					ownSeeds = append(ownSeeds, seed)
				}
			}
			for _, id := range queue {
				if i == 3 {
					if IsMTS(ID(id)) {
						ownQueue = append(ownQueue, id)
					}
					continue
				}
				if mtsRef(id) {
					continue
				}
				if subsonicRef(id) {
					if i == 2 && IsSubsonic(ID(id)) {
						ownQueue = append(ownQueue, id)
					}
				} else if i != 2 && !IsLocal(ID(id)) && !IsMusify(ID(id)) && IsZvuk(ID(id)) == (i == 1) {
					ownQueue = append(ownQueue, id)
				}
			}
			result[i], errs[i] = api.WaveWithSeeds(ctx, previous[i].Session, ownQueue, ownSeeds)
			if i != 2 && errs[i] != nil && previous[i].Session != "" && ctx.Err() == nil {
				result[i], errs[i] = api.WaveWithSeeds(ctx, "", ownQueue, ownSeeds)
			}
		}(i, api)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Wave{}, ctx.Err()
	}
	for i, v := range result {
		if i < len(previous) && errs[i] == nil && v.Session != "" {
			previous[i] = WaveContext{Session: v.Session, Batch: v.Batch}
		}
	}
	state.Yandex, state.Zvuk, state.Subsonic, state.MTS = previous[0], previous[1], previous[2], previous[3]
	raw, _ := json.Marshal(state)
	if len(raw)+len(mixedWavePrefix) > 4096 {
		return Wave{}, errors.New("Слишком большая сессия общей волны")
	}
	out := Wave{Session: mixedWavePrefix + string(raw), Batch: "mixed"}
	// Alternate sources with a random starting side. Only metadata is retained.
	var sources [5]int
	active, longest := 0, 0
	for i, v := range result {
		if errs[i] == nil && len(v.Sequence) > 0 {
			sources[active] = i
			active++
			longest = max(longest, len(v.Sequence))
		}
	}
	first := rand.IntN(max(1, active))
	seen := make(map[ID]bool, len(queue)+10)
	for _, id := range queue {
		key, _, _ := strings.Cut(id, ":")
		seen[ID(key)] = true
	}
	for p := 0; p < longest; p++ {
		for n := 0; n < active; n++ {
			i := sources[(first+n)%active]
			if errs[i] != nil || p >= len(result[i].Sequence) {
				continue
			}
			item := result[i].Sequence[p]
			if item.Track.ID != "" && IsSubsonic(item.Track.ID) == (i == 2) && !seen[item.Track.ID] && IsMusify(item.Track.ID) == (i == 4) && IsMTS(item.Track.ID) == (i == 3) && IsZvuk(item.Track.ID) == (i == 1) {
				out.Sequence = append(out.Sequence, item)
				seen[item.Track.ID] = true
			}
		}
	}
	if len(out.Sequence) == 0 {
		return Wave{}, errors.Join(errors.New("Общая волна не вернула новые треки"), errors.Join(errs[:]...))
	}
	return out, nil
}

func (s *Services) mixedFeedback(ctx context.Context, session, kind string, t Track, played float64) error {
	state, err := decodeMixedWave(session)
	if err != nil {
		return err
	}
	if t.ID == "" {
		if kind != "radioStarted" {
			return nil
		}
		var errs []error
		for i, api := range []*API{s.Yandex, s.Zvuk, s.MTS} {
			c := state.Yandex
			if i == 2 {
				c = state.MTS
			}
			if i == 1 {
				c = state.Zvuk
			}
			if api != nil && c.Session != "" {
				errs = append(errs, api.Feedback(ctx, c.Session, c.Batch, kind, t, played))
			}
		}
		return errors.Join(errs...)
	}
	api, c := s.Yandex, state.Yandex
	if IsMTS(t.ID) {
		api, c = s.MTS, state.MTS
	} else if IsZvuk(t.ID) {
		api, c = s.Zvuk, state.Zvuk
	}
	if api == nil || c.Session == "" {
		return nil
	}
	return api.Feedback(ctx, c.Session, c.Batch, kind, t, played)
}
func (s *Services) mixedWaveOptions(ctx context.Context) ([]WaveOption, error) {
	var out []WaveOption
	var errs []error
	haveYandexOptions := false
	for i, api := range []*API{s.Yandex, s.Zvuk, s.Subsonic, s.MTS} {
		if api == nil {
			continue
		}
		// Both services use the same filter names and values. Show each group once.
		if i == 3 && haveYandexOptions {
			continue
		}
		options, err := api.WaveOptions(ctx)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if i == 0 {
			haveYandexOptions = len(options) > 0
		}
		prefix := "yandex/"
		if i == 1 {
			prefix = "zvuk/"
		} else if i == 2 {
			prefix = "subsonic/"
		} else if i == 3 {
			prefix = "mts/"
		}
		for _, o := range options {
			o.Group = prefix + o.Group
			out = append(out, o)
		}
	}
	if len(out) == 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}
