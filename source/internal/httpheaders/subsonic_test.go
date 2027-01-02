package httpheaders

import (
	"net/http"
	"testing"
)

func TestSubsonicStreamPolicy(t *testing.T) {
	const path = "/library/rest/stream.view?id=abc&"
	const salted = "u=demo&t=test&s=salt"
	for _, tc := range []struct {
		base, auth string
		allowed    bool
	}{
		{"https://music.example", "apiKey=test", true},
		{"http://[::1]", salted, true},
		{"http://localhost:4533", salted, true},
		{"http://nas.local", salted, true},
		{"http://192.168.0.100:4533", salted, true},
		{"http://[fd00::1]", salted, true},
		{"http://music.example", salted, false},
		{"http://192.168.0.1.example", salted, false},
		{"http://192.168.0.1", "apiKey=test", false},
		{"https://demo:pass@music.example", salted, false},
		{"https://music.example", "u=demo&p=test", false},
		{"https://music.example", salted + "&p=test", false},
		{"http://127.0.0.1", salted + "&apiKey=test", false},
		{"https://music.example", "", false},
	} {
		req, err := http.NewRequest("GET", tc.base+path+tc.auth, nil)
		if err != nil {
			t.Fatal(err)
		}
		client, err := SubsonicStreamClient(req)
		if (err == nil) != tc.allowed || (client != nil) != tc.allowed {
			t.Errorf("unexpected policy for %s, allowed %t", tc.base, tc.allowed)
		}
	}
	req, _ := http.NewRequest("GET", "https://music.example/file.mp3", nil)
	if client, err := SubsonicStreamClient(req); client != nil || err != nil {
		t.Fatal("ordinary CDN path intercepted")
	}
}

func TestSubsonicSeparateDownloadPermission(t *testing.T) {
	for _, method := range []string{"download", "stream"} {
		req, err := http.NewRequest(http.MethodGet, "https://example.org/sub/rest/"+method+".view?id=1&apiKey=test", nil)
		if err != nil {
			t.Fatal(err)
		}
		client, err := SubsonicDownloadClient(req)
		if (err == nil && client != nil) != (method == "download") {
			t.Fatal("download policy", method, err)
		}
		client, err = SubsonicStreamClient(req)
		if (err == nil && client != nil) != (method == "stream") {
			t.Fatal("stream policy", method, err)
		}
	}
}
