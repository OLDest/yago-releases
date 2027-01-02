package store

import (
	"encoding/json"
	"errors"
	"strings"

	"yago/internal/mobile"
	"yago/internal/music"
)

func credentialMethod(device, action string) string {
	switch {
	case strings.HasSuffix(device, ":mts"):
		return "mtsCredential" + action
	case strings.HasSuffix(device, ":musify"):
		return "musifyCredential" + action
	case strings.HasSuffix(device, ":zvuk"):
		return "zvukCredential" + action
	case strings.HasSuffix(device, ":subsonic"):
		return "subsonicCredential" + action
	}
	return "credential" + action
}

func Save(device string, t music.Token) error {
	b, e := json.Marshal(t)
	if e != nil {
		return e
	}
	_, e = mobile.Call(credentialMethod(device, "Save"), string(b))
	return e
}

var ErrNoCredential = errors.New("no saved credential")

func Load(device string) (music.Token, error) {
	var t music.Token
	s, e := mobile.Call(credentialMethod(device, "Read"), device)
	if e != nil {
		return t, e
	}
	if s == "" {
		return t, ErrNoCredential
	}
	e = json.Unmarshal([]byte(s), &t)
	return t, e
}
func Delete(device string) error {
	_, e := mobile.Call(credentialMethod(device, "Delete"), device)
	return e
}
