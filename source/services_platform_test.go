//go:build windows || linux || android

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yago/internal/music"
)

func TestPlatformServicesProfilesAndRouting(t *testing.T) {
	if !zvukSupported() || !musifySupported() {
		t.Fatal("Звук and Musify must be available")
	}
	original := stateDir
	stateDir = t.TempDir()
	t.Cleanup(func() { stateDir = original })
	save := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(stateDir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	u := &UI{ctx: t.Context()}
	checkActions := func(actions ...string) {
		t.Helper()
		for _, action := range actions {
			if !slices.ContainsFunc(u.disc.entries, func(e menuEntry) bool { return e.Action == action }) {
				t.Fatalf("missing action %s in %s", action, u.disc.menu)
			}
		}
	}
	save("service-mode", "musify")
	save("musify-chart", "week")
	u.initServices()
	u.openSourcesMenu()
	checkActions("pick-wave-musify", "pick-wave-zvuk")
	u.openAccountsMenu()
	checkActions("service-musify-login", "login-zvuk")
	u.bindServiceMode()
	m := u.services.musify
	if u.services.mode != "musify" || m == nil || m.Client.SignedIn() || m.ChartSource() != "week" || u.api == nil || u.api.Backend != m {
		t.Fatal("Musify guest mode or chart setting was not restored")
	}
	u.openChartSettings()
	checkActions("musify-chart-week", "musify-chart-genres")
	firstID, err := guestMusifyInstallID(stateDir)
	if err != nil || len(firstID) != 32 {
		t.Fatal("invalid installation ID", err)
	}
	if again, err := guestMusifyInstallID(stateDir); err != nil || firstID != again {
		t.Fatal("installation ID changed", err)
	}
	if !u.serviceAction("service-musify-login") || !u.musifyLogin.open || u.musifyLogin.password.Mask == 0 {
		t.Fatal("missing Musify login form")
	}
	u.finishMusifyLogin(event{err: errors.New("denied")})
	if m.Client.SignedIn() || !u.musifyLogin.open {
		t.Fatal("failed login activated a session")
	}
	u.finishMusifyLogin(event{token: music.Token{Service: "musify", Access: "local-test"}, err: errors.New("no keyring")})
	if !m.Client.SignedIn() || !u.musifyLogin.sessionOnly || !strings.Contains(u.status, "до закрытия") || u.musifyLogin.open {
		t.Fatal("keyring unavailable should allow an in-memory session with a warning")
	}
	save("service-mode", "zvuk")
	u.initServices()
	u.registerService(event{token: music.Token{Service: "zvuk", Access: "local-test"}, account: music.Account{UID: "zvuk-1"}})
	u.bindServiceMode()
	if u.services.mode != "zvuk" || u.api == nil || u.api != u.services.zvuk || u.account.UID != "zvuk-1" {
		t.Fatal("Звук was not restored")
	}
	u.openAccountsMenu()
	checkActions("service-musify-reset", "logout-zvuk")
	u.services.mode = "all"
	u.bindServiceMode()
	group := u.api.Backend.(*music.Services)
	if group.Musify == nil || group.Musify.Backend != m || group.Zvuk != u.services.zvuk ||
		u.trackPlaybackAPI("musify-1").Backend != m || u.trackPlaybackAPI("zvuk-1") != u.services.zvuk {
		t.Fatal("incorrect routing in mixed mode")
	}
	u.services.mode = "musify"
	u.bindServiceMode()
	if !u.serviceAction("service-musify-reset") || m.Client.SignedIn() || u.musifyLogin.sessionOnly {
		t.Fatal("in-memory session was not removed")
	}
}
