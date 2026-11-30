package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBlocked(t *testing.T) {
	tests := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1", true},
		{"::1", true},
		{"10.1.2.3", true},
		{"172.16.0.1", true},
		{"192.168.1.1", true},
		{"169.254.169.254", true},
		{"100.64.0.1", true},
		{"0.0.0.0", true},
		{"0.1.2.3", true},
		{"192.0.0.1", true},
		{"198.18.0.1", true},
		{"240.0.0.1", true},
		{"255.255.255.255", true},
		{"224.0.0.1", true},
		{"fc00::1", true},
		{"fe80::1", true},
		{"fe80::1%eth0", true},
		{"ff02::1", true},
		{"::", true},
		{"::ffff:127.0.0.1", true},
		{"::ffff:10.0.0.1", true},
		{"64:ff9b::7f00:1", true},
		{"2001:db8::1", true},

		{"93.184.216.34", false},
		{"1.1.1.1", false},
		{"2606:4700:4700::1111", false},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			if got := blocked(netip.MustParseAddr(tt.addr)); got != tt.want {
				t.Errorf("blocked(%s) = %v; want %v", tt.addr, got, tt.want)
			}
		})
	}
}

func TestBlocksLoopbackServer(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer srv.Close()

	c := New(Options{})
	for _, u := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		_, err := c.Get(context.Background(), u, nil)
		if !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("Get(%s) error = %v; want ErrBlockedAddress", u, err)
		}
	}
	if hits != 0 {
		t.Errorf("server received %d requests; want 0", hits)
	}
}

func newTestClient(opts Options) *Client {
	opts.AllowPrivate = true
	return New(opts)
}

func TestGetOK(t *testing.T) {
	var gotUA, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/feed.xml", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, "<rss></rss>")
	}))
	defer srv.Close()

	resp, err := newTestClient(Options{}).Get(context.Background(), srv.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("StatusCode = %d; want 200", resp.StatusCode)
	}
	if string(resp.Body) != "<rss></rss>" {
		t.Errorf("Body = %q", resp.Body)
	}
	if want := srv.URL + "/feed.xml"; resp.URL.String() != want {
		t.Errorf("URL = %s; want %s", resp.URL, want)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/rss+xml" {
		t.Errorf("Content-Type = %q", ct)
	}
	if gotUA != defaultUserAgent {
		t.Errorf("User-Agent = %q; want %q", gotUA, defaultUserAgent)
	}
	if gotAccept != acceptHeader {
		t.Errorf("Accept = %q; want %q", gotAccept, acceptHeader)
	}
}

func TestCallerHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
	}))
	defer srv.Close()

	header := http.Header{}
	header.Set("If-None-Match", `W/"abc"`)
	header.Set("If-Modified-Since", "Mon, 02 Jan 2006 15:04:05 GMT")
	header.Set("User-Agent", "caller-agent")
	header.Set("Accept", "text/plain")
	if _, err := newTestClient(Options{UserAgent: "test-agent"}).Get(context.Background(), srv.URL, header); err != nil {
		t.Fatal(err)
	}

	if v := got.Get("If-None-Match"); v != `W/"abc"` {
		t.Errorf("If-None-Match = %q; want %q", v, `W/"abc"`)
	}
	if v := got.Get("If-Modified-Since"); v != "Mon, 02 Jan 2006 15:04:05 GMT" {
		t.Errorf("If-Modified-Since = %q; want Mon, 02 Jan 2006 15:04:05 GMT", v)
	}
	if v := got.Values("User-Agent"); len(v) != 1 || v[0] != "test-agent" {
		t.Errorf("User-Agent = %q; want only test-agent", v)
	}
	if v := got.Values("Accept"); len(v) != 1 || v[0] != acceptHeader {
		t.Errorf("Accept = %q; want only %q", v, acceptHeader)
	}
}

func TestCustomUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
	}))
	defer srv.Close()

	if _, err := newTestClient(Options{UserAgent: "test-agent"}).Get(context.Background(), srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	if gotUA != "test-agent" {
		t.Errorf("User-Agent = %q; want test-agent", gotUA)
	}
}

func TestNotFoundIsNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	resp, err := newTestClient(Options{}).Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("StatusCode = %d; want 404", resp.StatusCode)
	}
}

// redirectServer redirects /n to /n+1 until /stop, which returns 200.
func redirectServer(t *testing.T, stop int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if n >= stop {
			return
		}
		http.Redirect(w, r, "/"+strconv.Itoa(n+1), http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRedirectLimit(t *testing.T) {
	c := newTestClient(Options{MaxRedirects: 3})

	srv := redirectServer(t, 3)
	if _, err := c.Get(context.Background(), srv.URL+"/0", nil); err != nil {
		t.Errorf("3 redirects: error = %v; want nil", err)
	}

	srv = redirectServer(t, 4)
	_, err := c.Get(context.Background(), srv.URL+"/0", nil)
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Errorf("4 redirects: error = %v; want ErrTooManyRedirects", err)
	}
}

func TestPostForm(t *testing.T) {
	var gotMethod, gotType, gotUA, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotType, gotUA = r.Method, r.Header.Get("Content-Type"), r.Header.Get("User-Agent")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()

	form := url.Values{"List-Unsubscribe": {"One-Click"}}
	resp, err := newTestClient(Options{}).PostForm(context.Background(), srv.URL+"/unsub?id=1", form)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(resp.Body) != "ok" {
		t.Errorf("response = %d %q; want 200 \"ok\"", resp.StatusCode, resp.Body)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %s; want POST", gotMethod)
	}
	if gotType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q; want application/x-www-form-urlencoded", gotType)
	}
	if gotUA != defaultUserAgent {
		t.Errorf("User-Agent = %q; want %q", gotUA, defaultUserAgent)
	}
	if gotBody != "List-Unsubscribe=One-Click" {
		t.Errorf("body = %q; want List-Unsubscribe=One-Click", gotBody)
	}
}

func TestPostFormBlocksLoopback(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer srv.Close()

	_, err := New(Options{}).PostForm(context.Background(), srv.URL, url.Values{"a": {"b"}})
	if !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("PostForm error = %v; want ErrBlockedAddress", err)
	}
	if hits != 0 {
		t.Errorf("server received %d requests; want 0", hits)
	}
}

func TestPostFormRejectedURLs(t *testing.T) {
	c := newTestClient(Options{})
	for _, u := range []string{"mailto:unsub@example.com", "ftp://example.com/", "https://user:pw@example.com/"} {
		if _, err := c.PostForm(context.Background(), u, nil); err == nil {
			t.Errorf("PostForm(%s) error = nil; want an error", u)
		}
	}
}

// TestPostFormDoesNotFollowRedirects checks PostForm answers with the
// redirect itself, while Get on the same client still follows one.
func TestPostFormDoesNotFollowRedirects(t *testing.T) {
	var targetHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			targetHits++
			return
		}
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(Options{})
	resp, err := c.PostForm(context.Background(), srv.URL+"/start", url.Values{"a": {"b"}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusFound {
		t.Errorf("PostForm StatusCode = %d; want 302", resp.StatusCode)
	}
	if targetHits != 0 {
		t.Errorf("PostForm followed the redirect (%d hits on /target)", targetHits)
	}

	resp, err = c.Get(context.Background(), srv.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || targetHits != 1 {
		t.Errorf("Get: StatusCode = %d, /target hits = %d; want 200 and 1", resp.StatusCode, targetHits)
	}
}

func TestRedirectToUnsupportedScheme(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/feed.xml", http.StatusFound)
	}))
	defer srv.Close()

	_, err := newTestClient(Options{}).Get(context.Background(), srv.URL, nil)
	if !errors.Is(err, ErrUnsupportedScheme) {
		t.Errorf("error = %v; want ErrUnsupportedScheme", err)
	}
}

func TestBodyLimit(t *testing.T) {
	const max = 1024
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		w.Write(bytes.Repeat([]byte("a"), n))
	}))
	defer srv.Close()

	c := newTestClient(Options{MaxBodyBytes: max})

	resp, err := c.Get(context.Background(), srv.URL+"?n="+strconv.Itoa(max), nil)
	if err != nil {
		t.Fatalf("exactly MaxBodyBytes: error = %v", err)
	}
	if len(resp.Body) != max {
		t.Errorf("len(Body) = %d; want %d", len(resp.Body), max)
	}

	_, err = c.Get(context.Background(), srv.URL+"?n="+strconv.Itoa(max+1), nil)
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("MaxBodyBytes+1: error = %v; want ErrTooLarge", err)
	}
}

func slowServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTimeout(t *testing.T) {
	srv := slowServer(t)

	start := time.Now()
	_, err := newTestClient(Options{Timeout: 100 * time.Millisecond}).Get(context.Background(), srv.URL, nil)
	if err == nil {
		t.Fatal("error = nil; want timeout")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Get took %v; want about 100ms", d)
	}
}

func TestContextCancel(t *testing.T) {
	srv := slowServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := newTestClient(Options{}).Get(ctx, srv.URL, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v; want context.DeadlineExceeded", err)
	}
}

// These are rejected before any network access: the client allows private
// addresses, so a dial would succeed if one happened.
func TestRejectedURLs(t *testing.T) {
	tests := []struct {
		url  string
		want error
	}{
		{"file:///etc/passwd", ErrUnsupportedScheme},
		{"ftp://example.com/", ErrUnsupportedScheme},
		{"javascript:alert(1)", ErrUnsupportedScheme},
		{"example.com/feed", ErrUnsupportedScheme},
		{"http://user:pw@example.com/", errCredentials},
		{"http://user@example.com/", errCredentials},
	}
	c := newTestClient(Options{})
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			_, err := c.Get(context.Background(), tt.url, nil)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v; want %v", err, tt.want)
			}
		})
	}
}

func TestTransient(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"too large", ErrTooLarge, false},
		{"blocked address", ErrBlockedAddress, false},
		{"unsupported scheme", ErrUnsupportedScheme, false},
		{"too many redirects", ErrTooManyRedirects, false},
		{"wrapped too large", fmt.Errorf("get: %w", ErrTooLarge), false},
		{"wrapped blocked address", fmt.Errorf("get: %w", ErrBlockedAddress), false},
		{"wrapped unsupported scheme", fmt.Errorf("get: %w", ErrUnsupportedScheme), false},
		{"wrapped too many redirects", fmt.Errorf("get: %w", ErrTooManyRedirects), false},
		{"network error", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, true},
		{"deadline exceeded", context.DeadlineExceeded, true},
		{"other error", errors.New("something went wrong"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Transient(tt.err); got != tt.want {
				t.Errorf("Transient(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
