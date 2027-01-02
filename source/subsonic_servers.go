package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"yago/internal/music"
	"yago/internal/store"
	"yago/internal/subsonic"
)

type serverProfile struct {
	serverCredentials
	api *music.API
}

func (p serverProfile) client() *subsonic.Client { return p.api.Backend.(*subsonic.Client) }

func (u *UI) activeServer() *subsonic.Client {
	if api := u.services.subsonic; api != nil {
		c, _ := api.Backend.(*subsonic.Client)
		return c
	}
	return nil
}

func (u *UI) serverForID(id music.ID) *subsonic.Client {
	if !music.IsSubsonic(id) {
		return nil
	}
	if c := u.activeServer(); c != nil && c.Owns(id) {
		return c
	}
	for _, p := range u.services.servers {
		if p.client().Owns(id) {
			return p.client()
		}
	}
	return nil
}

func (u *UI) serverClients() []*subsonic.Client {
	out := make([]*subsonic.Client, 0, len(u.services.servers))
	for _, p := range u.services.servers {
		out = append(out, p.client())
	}
	if len(out) == 0 {
		if c := u.activeServer(); c != nil {
			return []*subsonic.Client{c}
		}
	}
	return out
}

func (u *UI) visibleServerAPI() *music.API {
	if !u.serverVisible() {
		return nil
	}
	if u.services.mode == "all" && u.services.serverGroup != nil {
		return u.services.serverGroup
	}
	return u.services.subsonic
}

func (u *UI) updateServerGroup() {
	u.services.serverGroup = nil
	if len(u.services.servers) > 1 {
		u.services.serverGroup = &music.API{Backend: subsonic.NewGroup(u.serverClients())}
	}
}

func (u *UI) serverSourceEntries() []menuEntry {
	if len(u.services.servers) == 0 {
		return []menuEntry{{Label: serviceName("subsonic"), Action: "service-subsonic", Selected: u.services.mode == "subsonic"}}
	}
	var entries []menuEntry
	for _, c := range u.serverClients() {
		id := c.Identity().UID
		entries = append(entries, menuEntry{Label: "Navidrome · " + c.Label(), Action: "select-" + string(id), Selected: u.services.mode == "subsonic" && u.services.subsonicAccount.UID == id})
	}
	return entries
}

func (u *UI) selectServer(api *music.API) {
	u.services.subsonic = api
	u.services.subsonicAccount = music.Account{}
	if c := u.activeServer(); c != nil {
		u.services.subsonicAccount = c.Identity()
	}
}

func (u *UI) serverProfileAction(action string) bool {
	selecting := strings.HasPrefix(action, "select-subsonic-")
	if !selecting && !strings.HasPrefix(action, "disconnect-subsonic-") {
		return false
	}
	_, raw, _ := strings.Cut(action, "-")
	for i, p := range u.services.servers {
		if string(p.client().Identity().UID) != raw {
			continue
		}
		if selecting {
			if p.api == u.services.subsonic && u.services.mode == "subsonic" {
				u.showServerLibrary()
				return true
			}
			u.selectServer(p.api)
			u.services.mode = "subsonic"
			u.applyServiceMode(true)
			u.showServerLibrary()
			if err := os.WriteFile(filepath.Join(stateDir, "service-mode"), []byte("subsonic"), 0600); err != nil || u.rememberServerSelection() != nil {
				u.status = "Не удалось сохранить выбор сервера"
			}
			return true
		}
		// A failed credential delete must not silently bring back an account after restart.
		remaining := append([]serverProfile(nil), u.services.servers[:i]...)
		remaining = append(remaining, u.services.servers[i+1:]...)
		if u.services.serverWarning == "" {
			if err := saveServerProfiles(u.device, remaining); err != nil {
				u.status = "Не удалось удалить вход в хранилище"
				return true
			}
		}
		u.services.servers = remaining
		if p.api == u.services.subsonic {
			u.selectServer(nil)
			if len(remaining) > 0 {
				u.selectServer(remaining[0].api)
			}
			_ = u.rememberServerSelection()
		}
		u.updateServerGroup()
		u.applyServiceMode(true)
		u.status = "Сервер отключён"
		return true
	}
	return true
}

func (u *UI) rememberServerSelection() error {
	if u.services.serverWarning != "" {
		return nil
	}
	// Keep credentials and server addresses out of the application state.
	return os.WriteFile(filepath.Join(stateDir, "server-selected"), []byte(u.services.subsonicAccount.UID), 0600)
}

func saveServerProfiles(device string, profiles []serverProfile) error {
	key := credentialKey(device, "subsonic")
	if len(profiles) == 0 {
		return store.Delete(key)
	}
	if len(profiles) == 1 {
		return store.Save(key, profiles[0].token())
	}
	b, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	return store.Save(key, music.Token{Service: "subsonic", Access: string(b)})
}

func decodeServerProfiles(t music.Token, selected music.ID) ([]serverProfile, *music.API, error) {
	var records []serverCredentials
	var one serverCredentials
	fail := errors.New("Не удалось прочитать сохранённые серверы")
	if t.Service != "subsonic" {
		return nil, nil, fail
	}
	if json.Unmarshal([]byte(t.Access), &one) == nil {
		records = []serverCredentials{one}
	} else if json.Unmarshal([]byte(t.Access), &records) != nil || len(records) == 0 {
		return nil, nil, fail
	}
	var active *music.API
	profiles := make([]serverProfile, 0, len(records))
	for _, record := range records {
		client, err := subsonic.New(record.Server, record.User, record.Secret)
		if err != nil {
			return nil, nil, err
		}
		api := &music.API{Backend: client}
		profiles = append(profiles, serverProfile{record, api})
		if active == nil || client.Identity().UID == selected {
			active = api
		}
	}
	return profiles, active, nil
}

func (u *UI) attachedAccounts() []music.Account {
	accounts := []music.Account{u.services.yandexAccount, u.services.zvukAccount, u.mts.account}
	if len(u.services.servers) == 0 {
		return append(accounts, u.services.subsonicAccount)
	}
	for _, p := range u.services.servers {
		accounts = append(accounts, p.client().Identity())
	}
	return accounts
}

func belongsTo(owner, id music.ID) bool {
	if music.IsSubsonic(owner) {
		return strings.HasPrefix(string(id), string(owner)+"-")
	}
	return music.Source(id) == music.Source(owner)
}
