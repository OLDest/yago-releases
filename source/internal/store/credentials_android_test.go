package store

import "testing"

func TestAndroidCredentialIsolation(t *testing.T) {
	for key, method := range map[string]string{
		"device":          "credential",
		"device:mts":      "mtsCredential",
		"device:musify":   "musifyCredential",
		"device:zvuk":     "zvukCredential",
		"device:subsonic": "subsonicCredential",
	} {
		for _, action := range []string{"Save", "Read", "Delete"} {
			if got := credentialMethod(key, action); got != method+action {
				t.Fatalf("%s %s misrouted to %s", key, action, got)
			}
		}
	}
}
