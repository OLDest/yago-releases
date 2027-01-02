//go:build linux && !android

package main

import (
	"net/url"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestFolderPortalResult(t *testing.T) {
	const folder = "/home/Юля/Музыка 🎵 #100% "
	uri := (&url.URL{Scheme: "file", Path: folder}).String()
	response := func(status uint32, uris ...string) []any {
		return []any{status, map[string]dbus.Variant{"uris": dbus.MakeVariant(uris)}}
	}
	if got, err := folderPortalResult(response(0, uri)); got != folder || err != nil {
		t.Fatalf("selected = %q, %v", got, err)
	}
	if got, err := folderPortalResult(response(1)); got != "" || err != nil {
		t.Fatalf("cancel = %q, %v", got, err)
	}
	for _, body := range [][]any{
		nil, {"bad", 0}, response(2), response(0), response(0, uri, uri),
		response(0, "file://remote/home"), response(0, "smb://host/folder"),
		response(0, "file:relative"), response(0, "file:///tmp/%00"),
	} {
		if got, err := folderPortalResult(body); got != "" || err == nil {
			t.Fatalf("invalid response %v yielded %q, %v", body, got, err)
		}
	}
}
