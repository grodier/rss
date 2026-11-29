package discovery

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// Owner returns the address of the site that owns u, a post or video on a
// platform with an owner rule (a YouTube video -> its channel), from the
// platform's oEmbed answer's author_url. It returns u, and fetches nothing,
// when u isn't such an address; and u when the request fails or the answer
// doesn't name an owner on the same platform whose key has a path.
func Owner(ctx context.Context, f Fetcher, u *url.URL) *url.URL {
	p, ok := platformFor(keyHost(u))
	if !ok || p.ownerURL == nil {
		return u
	}
	raw := p.ownerURL(u)
	if raw == "" {
		return u
	}
	endpoint, err := url.Parse(raw)
	if err != nil {
		return u
	}

	resp, err := f.Get(ctx, raw, nil)
	if err != nil || !ok2xx(resp.StatusCode) {
		return u
	}
	var answer struct {
		AuthorURL string `json:"author_url"`
	}
	if err := json.Unmarshal(resp.Body, &answer); err != nil || answer.AuthorURL == "" {
		return u
	}

	// author_url is absolute for a video but relative for a playlist
	// ("/channel/UC…"), so it's resolved against the endpoint's host.
	ref, err := url.Parse(answer.AuthorURL)
	if err != nil {
		return u
	}
	owner, err := ParseInput(endpoint.ResolveReference(ref).String())
	if err != nil {
		return u
	}
	key := SiteKey(owner)
	if KeyHost(key) != keyHost(endpoint) || !hasPath(key) {
		return u
	}
	return owner
}

// YouTube.

// youtubeVideoID is a YouTube video's ID.
var youtubeVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// youtubeOwnerURL: a video, /watch?v=ID, /shorts/ID or /live/ID on
// youtube.com, or youtu.be/ID, -> the oEmbed request for /watch?v=ID.
func youtubeOwnerURL(u *url.URL) string {
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	var id string
	switch {
	case keyHost(u) == "youtu.be":
		if len(segs) == 1 {
			id = segs[0]
		}
	case len(segs) == 1 && segs[0] == "watch":
		id = u.Query().Get("v")
	case len(segs) == 2 && (segs[0] == "shorts" || segs[0] == "live"):
		id = segs[1]
	}
	if !youtubeVideoID.MatchString(id) {
		return ""
	}
	return "https://www.youtube.com/oembed?format=json&url=" + url.QueryEscape("https://www.youtube.com/watch?v="+id)
}
