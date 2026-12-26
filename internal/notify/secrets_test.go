package notify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/domain"
)

// An error is stored, logged and shown to viewers: no secret may be in it,
// whether the target is away or repeats what it was sent.
func TestErrorsNameNoSecrets(t *testing.T) {
	reg, err := NewRegistry(Options{AllowPrivateTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	var reply string // what the server repeats of the request
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "denied: "+reply)
	}))
	defer echo.Close()
	cases := map[string]struct {
		kind domain.ChannelKind
		cfg  string
		sent string
	}{
		"slackhook": {domain.ChannelSlackhook, `{"url":"%s/services/T0/s3cret"}`, "/services/T0/s3cret"},
		"webhook":   {domain.ChannelWebhook, `{"url":"%s/x","headers":{"X-Token":"s3cret"}}`, "X-Token: s3cret"},
		"ntfy":      {domain.ChannelNtfy, `{"url":"%s","topic":"t","token":"tk_s3cret"}`, "Bearer tk_s3cret"},
		"gotify":    {domain.ChannelGotify, `{"url":"%s","token":"s3cret"}`, "s3cret"},
		"matrix":    {domain.ChannelMatrix, `{"homeserver":"%s","room_id":"!a:b","access_token":"s3cret"}`, "Bearer s3cret"},
	}
	for name, tc := range cases {
		for where, base := range map[string]string{"away": "http://127.0.0.1:1", "echo": echo.URL} {
			t.Run(name+"/"+where, func(t *testing.T) {
				reply = tc.sent
				err := reg.Send(context.Background(), tc.kind, []byte(fmt.Sprintf(tc.cfg, base)), Notification{Test: true})
				if err == nil {
					t.Fatal("no error")
				}
				if strings.Contains(err.Error(), "s3cret") {
					t.Errorf("secret in %q", err)
				}
				if where == "echo" && !strings.Contains(err.Error(), "***") {
					t.Errorf("the answer is missing: %q", err)
				}
				if where == "away" && !strings.HasPrefix(err.Error(), "dial tcp 127.0.0.1:1:") {
					t.Errorf("the error lost its reason: %q", err)
				}
			})
		}
	}
}
