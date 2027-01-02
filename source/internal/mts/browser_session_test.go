package mts

import (
	"context"
	"strings"
	"testing"
)

func TestValidSessionToken(t *testing.T) {
	for _, token := range []string{"fake-secret", strings.Repeat("x", 8192)} {
		if !validSessionToken(token) {
			t.Fatalf("valid token rejected: %q", token[:min(len(token), 16)])
		}
	}
	for _, token := range []string{"", "ya_token=fake-secret", "token:secret", strings.Repeat("x", 8193), "secret\nnext", "secret\x00", "секрет"} {
		if validSessionToken(token) {
			t.Fatalf("invalid token accepted: %q", token[:min(len(token), 16)])
		}
	}
}

func TestSessionTokenExpression(t *testing.T) {
	// The expression must read the site's own storage, re-check the origin
	// inside the page and reject oversized or control-character tokens.
	for _, want := range []string{"music.mts.ru", "ya_token", "8192", "localStorage"} {
		if !strings.Contains(sessionTokenExpression, want) {
			t.Fatalf("expression missing %q", want)
		}
	}
}

func TestSessionCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sessionCanceled(ctx); !strings.Contains(err.Error(), "отменён") {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	<-deadline.Done()
	if err := sessionCanceled(deadline); !strings.Contains(err.Error(), "истекло") {
		t.Fatal(err)
	}
}
