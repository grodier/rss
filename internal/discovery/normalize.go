// Package discovery finds the feeds a website publishes.
package discovery

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// maxInputLen is the longest search input ParseInput accepts, in bytes.
const maxInputLen = 2048

// ErrNotURL is returned by ParseInput when the input is not a website address.
var ErrNotURL = errors.New("discovery: not a website address")

// spaceAroundSeparators matches a ".", "/" or ":" with the whitespace around
// it, which phone keyboards insert ("npr. org").
var spaceAroundSeparators = regexp.MustCompile(`\s*([./:])\s*`)

// handleName is a handle's account name: at most 64 characters, starting with
// a letter, digit or "_" (handleAddress also refuses a trailing ".").
const handleName = `[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}`

// handle matches a fediverse handle ("@bob@mastodon.social"), a Bluesky
// handle ("@alice.bsky.social"), or a Reddit name ("r/golang", "/u/bob"). Its
// groups are, in order: the fediverse name and host, the Bluesky handle, and
// Reddit's "r" or "u" and the name.
var handle = regexp.MustCompile(`^(?:@(` + handleName + `)@([A-Za-z0-9.-]+)|@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+)|/?([ru])/(` + handleName + `))$`)

// handleAddress returns the profile address of q, a whole handle (see
// handle), and true; or "", false when q isn't one. Case is kept as typed:
// ParseInput lowercases the host and SiteKey the rest where it should.
func handleAddress(q string) (string, bool) {
	m := handle.FindStringSubmatch(q)
	switch {
	case m == nil:
		return "", false
	case m[1] != "":
		if strings.HasSuffix(m[1], ".") || !validHost(strings.ToLower(m[2])) {
			return "", false
		}
		return "https://" + m[2] + "/@" + m[1], true
	case m[3] != "":
		if !validHost(strings.ToLower(m[3])) {
			return "", false
		}
		return "https://bsky.app/profile/" + m[3], true
	default:
		if strings.HasSuffix(m[5], ".") {
			return "", false
		}
		if m[4] == "u" {
			return "https://www.reddit.com/user/" + m[5], true
		}
		return "https://www.reddit.com/r/" + m[5], true
	}
}

// ParseInput turns user input into an absolute http(s) URL to fetch. Input
// without a scheme is treated as https. Whitespace next to ".", "/" or ":" is
// removed ("npr. org" -> npr.org); any other whitespace means q isn't an
// address, so free text isn't glued into one. It returns ErrNotURL if q is not
// a website address: anything other than http(s), userinfo, IP literals and
// hosts that aren't a dotted domain name are rejected. A handle on a platform
// ("@bob@mastodon.social", "@alice.bsky.social", "r/golang") becomes its
// profile's address (handleAddress). An address on a
// platform's alias host, or a Tumblr blog's on tumblr.com, is rewritten to
// its main address (canonicalAddress), so nothing fetches or stores the alias.
func ParseInput(q string) (*url.URL, error) {
	q = spaceAroundSeparators.ReplaceAllString(strings.TrimSpace(q), "$1")
	if q == "" || len(q) > maxInputLen || strings.IndexFunc(q, unicode.IsSpace) >= 0 {
		return nil, ErrNotURL
	}

	if addr, ok := handleAddress(q); ok {
		q = addr
	} else if scheme, _, ok := strings.Cut(q, "://"); ok {
		scheme = strings.ToLower(scheme)
		if scheme != "http" && scheme != "https" {
			return nil, ErrNotURL
		}
	} else {
		q = "https://" + q
	}

	u, err := url.Parse(q)
	if err != nil || u.User != nil || !validHost(strings.ToLower(u.Hostname())) {
		return nil, ErrNotURL
	}

	canonicalize(u)
	canonicalAddress(u)
	return u, nil
}

// CanonicalFeedURL returns the form used as feeds.url: lowercase scheme and
// host, default port removed, fragment removed, empty path -> "/". Path and
// query are otherwise kept as-is. Does not change http <-> https. An alias
// host becomes its platform's main host (old.reddit.com -> www.reddit.com),
// so a feed has one URL whichever address it was found at.
func CanonicalFeedURL(u *url.URL) string {
	c := *u
	canonicalize(&c)
	aliasHost(&c)
	return c.String()
}

// canonicalize lowercases u's scheme and host, drops the scheme's default
// port and the fragment, and sets an empty path to "/".
func canonicalize(u *url.URL) {
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	if port := u.Port(); (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		host = strings.TrimSuffix(host, ":"+port)
	}
	u.Host = host
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
		u.RawPath = ""
	}
}

// validHost reports whether host (already lowercase) is a domain name with at
// least two labels, each 1–63 characters of [a-z0-9-] not starting or ending
// with "-", whose last label is at least two letters or starts with "xn--",
// and is one still without a leading "www.", as its site key has it
// (keyHost): "www.newsletters" would key to rss.NewsletterSiteHost. IP
// literals are rejected: sites are identified by name.
func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	return validDomain(host) && validDomain(strings.TrimPrefix(host, "www."))
}

// validDomain is validHost's check of one name.
func validDomain(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !validLabel(label) {
			return false
		}
	}
	tld := labels[len(labels)-1]
	return strings.HasPrefix(tld, "xn--") || (len(tld) >= 2 && isLetters(tld))
}

func validLabel(label string) bool {
	if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, c := range []byte(label) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func isLetters(s string) bool {
	for _, c := range []byte(s) {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}
