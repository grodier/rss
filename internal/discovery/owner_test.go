package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/grodier/rss/internal/fetch"
)

func TestOwner(t *testing.T) {
	t.Parallel()

	const oembed = "https://www.youtube.com/oembed?format=json&url=https%3A%2F%2Fwww.youtube.com%2Fwatch%3Fv%3DdQw4w9WgXcQ"
	answer := func(body string) map[string]*fetch.Response {
		return map[string]*fetch.Response{oembed: {StatusCode: http.StatusOK, Body: []byte(body)}}
	}
	channel := answer(`{"title":"A video","author_name":"Rick Astley","author_url":"https://www.youtube.com/@RickAstleyYT"}`)

	tests := []struct {
		name      string
		in        string
		responses map[string]*fetch.Response
		errs      map[string]error
		want      string
		gets      []string
	}{
		// Videos resolve to their channel.
		{name: "watch", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42", responses: channel, want: "https://www.youtube.com/@RickAstleyYT", gets: []string{oembed}},
		{name: "shorts", in: "https://www.youtube.com/shorts/dQw4w9WgXcQ", responses: channel, want: "https://www.youtube.com/@RickAstleyYT", gets: []string{oembed}},
		{name: "live", in: "https://youtube.com/live/dQw4w9WgXcQ?feature=share", responses: channel, want: "https://www.youtube.com/@RickAstleyYT", gets: []string{oembed}},
		{name: "youtu.be", in: "https://youtu.be/dQw4w9WgXcQ?si=abc", responses: channel, want: "https://www.youtube.com/@RickAstleyYT", gets: []string{oembed}},
		{name: "relative author_url", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", responses: answer(`{"author_url":"/channel/UC123"}`), want: "https://www.youtube.com/channel/UC123", gets: []string{oembed}},

		// A failed resolution leaves the address as it is.
		{name: "404", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},
		{name: "not JSON", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", responses: answer(`<html>sorry</html>`), want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},
		{name: "no author_url", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", responses: answer(`{"title":"A video"}`), want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},
		{name: "off-platform author_url", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", responses: answer(`{"author_url":"https://example.com/x"}`), want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},
		{name: "author_url without a path", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", responses: answer(`{"author_url":"https://www.youtube.com/"}`), want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},
		{name: "fetch fails", in: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", errs: map[string]error{oembed: errors.New("connection refused")}, want: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", gets: []string{oembed}},

		// Addresses that aren't videos fetch nothing.
		{name: "channel", in: "https://www.youtube.com/@name", want: "https://www.youtube.com/@name"},
		{name: "another host", in: "https://example.com/watch?v=dQw4w9WgXcQ", want: "https://example.com/watch?v=dQw4w9WgXcQ"},
		{name: "malformed ID", in: "https://www.youtube.com/watch?v=a/b", want: "https://www.youtube.com/watch?v=a/b"},
		{name: "short ID", in: "https://youtu.be/abc", want: "https://youtu.be/abc"},
		{name: "youtu.be without an ID", in: "https://youtu.be/", want: "https://youtu.be/"},
		{name: "shorts with more path", in: "https://www.youtube.com/shorts/dQw4w9WgXcQ/x", want: "https://www.youtube.com/shorts/dQw4w9WgXcQ/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, err := ParseInput(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			f := &fakeFetcher{responses: tt.responses, errs: tt.errs}
			if got := Owner(context.Background(), f, u).String(); got != tt.want {
				t.Errorf("Owner(%s) = %s, want %s", tt.in, got, tt.want)
			}
			if !slices.Equal(f.gets, tt.gets) {
				t.Errorf("fetched %q, want %q", f.gets, tt.gets)
			}
		})
	}

	t.Run("context ended", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		u, _ := url.Parse("https://www.youtube.com/watch?v=dQw4w9WgXcQ")
		f := &fakeFetcher{responses: channel}
		if got := Owner(ctx, f, u); got != u {
			t.Errorf("Owner = %s, want %s", got, u)
		}
	})
}
