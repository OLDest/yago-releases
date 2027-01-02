package audio

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidatedCodecDetectsTaggedFLAC(t *testing.T) {
	raw, _ := testFLAC(t, 16)
	file := filepath.Join(t.TempDir(), "audio.part")
	if err := os.WriteFile(file, taggedData(64, raw), 0600); err != nil {
		t.Fatal(err)
	}
	if codec, err := ValidatedCodec(file); err != nil || codec != "flac" {
		t.Fatal(codec, err)
	}
}

func TestSubsonicSpool(t *testing.T) {
	raw, want := testFLAC(t, 16)
	var output bytes.Buffer
	old := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(old)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/music/rest/stream.view" {
			t.Error("redirect followed")
			return
		}
		if r.Header.Get("User-Agent") != "YaGo" || r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("Referer") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected headers")
		}
		switch r.URL.Query().Get("id") {
		case "ok":
			w.Header().Set("Content-Type", "audio/flac")
			w.Write(raw)
		case "redirect":
			http.Redirect(w, r, "/unexpected?token=sensitive", http.StatusFound)
		case "error":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, "{\"error\":\"sensitive\"}")
		}
	}))
	defer server.Close()
	for _, id := range []string{"ok", "redirect", "error"} {
		sp, err := OpenStream(t.Context(), server.URL+"/music/rest/stream.view?u=test&t=sensitive&s=salt&id="+id, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(sp.Reader(t.Context()))
		sp.Close()
		if id == "ok" {
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatal("incomplete stream", err)
			}
			dec, err := newPCMDecoder(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			pcm, err := io.ReadAll(dec)
			if err != nil || !bytes.Equal(pcm, want) {
				t.Fatal("decoded bytes differ", err)
			}
		} else if err == nil || len(got) > 0 || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("unfiltered error or body")
		}
	}
	if strings.Contains(output.String(), "sensitive") {
		t.Fatal("query or server error logged")
	}
}
