package outbound

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPrivate(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "10.1.2.3": true, "169.254.169.254": true, "0.0.0.0": true, "::1": true, "fd00::1": true, "fe80::1": true,
		"100.64.0.1": true, "100.127.255.254": true, "::ffff:100.64.0.1": true, "64:ff9b::a00:1": true, "64:ff9b::a9fe:a9fe": true,
		"100.128.0.1": false, "1.1.1.1": false, "64:ff9b::101:101": false, "2606:4700::1111": false,
	} {
		if got := IsPrivate(net.ParseIP(addr)); got != want {
			t.Errorf("IsPrivate(%s) = %v, want %v", addr, got, want)
		}
	}
}

// With private targets off, a proxy on a private address is still used and
// the target is judged, not the proxy.
func TestPrivateGuardBehindAProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "via proxy")
	}))
	defer proxy.Close()
	env, err := New(Options{Proxy: proxy.URL})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: env.Transport}
	for url, ok := range map[string]bool{
		"http://1.1.1.1/": true, "http://169.254.169.254/latest": false, "http://10.0.0.5/": false, "http://1.1.1.1/hop": false,
	} {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
		}
		var refused RefusedError
		if ok != (err == nil) || (!ok && !errors.As(err, &refused)) {
			t.Errorf("%s: err = %v, want allowed %v", url, err, ok)
		}
	}
}
