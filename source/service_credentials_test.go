package main

import "testing"

func TestProviderCredentialKeyIsolation(t *testing.T) {
	if credentialKey("device", "yandex") != "device" {
		t.Fatal("legacy Yandex key changed")
	}
	for _, provider := range []string{"mts", "musify", "zvuk", "subsonic"} {
		if got := credentialKey("device", provider); got != "device:"+provider {
			t.Fatalf("%s credential misrouted to %s", provider, got)
		}
	}
}
