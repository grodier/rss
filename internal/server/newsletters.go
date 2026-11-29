package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"

	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/rss"
	"golang.org/x/text/unicode/norm"
)

// hasFeature reports whether the request's reader can use feature, one of
// the rss.Feature constants: they have it, and for newsletters
// -newsletter-domain is set too.
func (s *Server) hasFeature(r *http.Request, feature rss.Feature) bool {
	if feature == rss.FeatureNewsletters && s.config.NewsletterDomain == "" {
		return false
	}
	sess, ok := s.authenticatedSession(r)
	return ok && sess.User.Features.Has(feature)
}

// requireFeature answers 404 unless the reader can use feature (hasFeature),
// as debug routes do, so a reader without it can't tell the routes exist.
func (s *Server) requireFeature(feature rss.Feature) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !s.hasFeature(r, feature) {
				s.notFoundResponse(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newsletterLocalPartMax is how many letters of the reader's name a local
// part keeps.
const newsletterLocalPartMax = 20

// newsletterAlphabet is the random part's alphabet: lowercase letters and
// digits without l, o, 0 and 1, which are easy to misread.
const newsletterAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

// newsletterRandomLen is the random part's length: 32^6, about a billion.
const newsletterRandomLen = 6

// transliterations are the letters NFKD doesn't take apart into an ASCII
// letter and an accent.
var transliterations = map[rune]string{
	'ø': "o", 'ß': "ss", 'æ': "ae", 'œ': "oe", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th", 'ı': "i",
}

// newsletterLocalPart makes the part before the @ of a new address from the
// reader's name: its letters as lowercase ASCII (common letters
// transliterated, other accents removed, everything else dropped), at most
// newsletterLocalPartMax, or "reader" if none are left; a dot; and
// newsletterRandomLen characters of newsletterAlphabet read from random.
// The name makes it recognizable in a sign-up form, and the random part
// unguessable. It never has a hyphen, so the admin's canary address (#844)
// can't be a reader's.
func newsletterLocalPart(name string, random io.Reader) (string, error) {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(name)) {
		if b.Len() >= newsletterLocalPartMax {
			break
		}
		// After NFKD an accented letter is its base letter and a combining
		// mark, which is dropped with everything else that isn't a-z.
		t, ok := transliterations[r]
		if !ok {
			t = string(r)
		}
		for _, c := range t {
			if c >= 'a' && c <= 'z' && b.Len() < newsletterLocalPartMax {
				b.WriteRune(c)
			}
		}
	}
	prefix := b.String()
	if prefix == "" {
		prefix = "reader"
	}

	buf := make([]byte, newsletterRandomLen)
	if _, err := io.ReadFull(random, buf); err != nil {
		return "", err
	}
	suffix := make([]byte, newsletterRandomLen)
	for i, c := range buf {
		// 256 is a multiple of 32, so every character is equally likely.
		suffix[i] = newsletterAlphabet[int(c)%len(newsletterAlphabet)]
	}
	return prefix + "." + string(suffix), nil
}

// newsletterAddressTries is how many random parts a new address tries
// before giving up on duplicates.
const newsletterAddressTries = 3

// newsletterPage is Settings › Newsletters' data.
type newsletterPage struct {
	Nav   navData
	Flash string
	// Address is the reader's address at the newsletter domain, "" before
	// they've got one.
	Address string
	// Error is a refusal of Get a new address.
	Error string
	// Waiting is the confirmations (and Gmail's forwarding confirmation)
	// waiting for the reader, and Other their other mail, newest first
	// (#833).
	Waiting []rss.HeldEmail
	Other   []rss.HeldEmail
}

// settingsNewslettersHandler shows Settings › Newsletters: the reader's
// address, or Get your address before they have one, then the mail waiting
// for them (#833).
func (s *Server) settingsNewslettersHandler(w http.ResponseWriter, r *http.Request) {
	s.renderSettingsNewsletters(w, r, http.StatusOK, "")
}

func (s *Server) renderSettingsNewsletters(w http.ResponseWriter, r *http.Request, status int, errMsg string) {
	nav := s.nav(r, "settings")
	data := newsletterPage{
		Nav:   nav,
		Flash: s.sessionManager.PopString(r.Context(), "flash"),
		Error: errMsg,
	}
	a, err := s.services.NewsletterService.CurrentAddress(r.Context(), nav.User.ID)
	switch {
	case errors.Is(err, rss.ErrNoRecord):
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	default:
		data.Address = a.Email(s.config.NewsletterDomain)
	}
	held, err := s.services.NewsletterService.HeldEmails(r.Context(), nav.User.ID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	for _, h := range held {
		if h.Kind == rss.HeldOther {
			data.Other = append(data.Other, h)
		} else {
			data.Waiting = append(data.Waiting, h)
		}
	}
	if err := s.renderHTML(w, status, "settings_newsletters.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// newNewsletterAddress makes user a new current address, trying another
// random part while the local part is another address's, up to
// newsletterAddressTries times.
func (s *Server) newNewsletterAddress(ctx context.Context, user rss.User) error {
	var err error
	for range newsletterAddressTries {
		localPart, lpErr := newsletterLocalPart(user.Name, rand.Reader)
		if lpErr != nil {
			return lpErr
		}
		_, err = s.services.NewsletterService.NewAddress(ctx, user.ID, localPart)
		if !errors.Is(err, rss.ErrDuplicateAddress) {
			return err
		}
	}
	return err
}

// newsletterAddressForm is Get your address (no New) and Get a new address
// (New). ReturnTo is where to go after, checked with SafeReturnPath, so My
// feeds' Newsletters view (#832) can post here too.
type newsletterAddressForm struct {
	New      bool   `form:"new"`
	ReturnTo string `form:"return_to"`
}

// settingsNewsletterAddressHandler makes the reader an address: their first
// (Get your address), or a new one that retires the current one, which
// keeps receiving for rss.NewsletterRetiredFor (Get a new address), at most
// once a day. A first address asked for twice (a double submit) just shows
// the one made.
func (s *Server) settingsNewsletterAddressHandler(w http.ResponseWriter, r *http.Request) {
	var form newsletterAddressForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	user := s.nav(r, "").User
	back := httpserve.SafeReturnPath(form.ReturnTo, "/settings/newsletters")

	_, err := s.services.NewsletterService.CurrentAddress(r.Context(), user.ID)
	hadAddress := err == nil
	switch {
	case hadAddress && !form.New:
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case err != nil && !errors.Is(err, rss.ErrNoRecord):
		s.serverErrorHTML(w, r, err)
		return
	}

	switch err := s.newNewsletterAddress(r.Context(), user); {
	case err == nil:
		if hadAddress {
			s.sessionManager.Put(r.Context(), "flash", "Here's your new address. Your old one keeps working for 30 days, so you can move your newsletters over.")
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, rss.ErrAddressTooRecent) && !hadAddress:
		// Another request made the first address meanwhile.
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, rss.ErrAddressTooRecent):
		s.renderSettingsNewsletters(w, r, http.StatusTooManyRequests, "You can get a new address once a day.")
	default:
		s.serverErrorHTML(w, r, err)
	}
}

// replyURL is Reply by email's mailto: link for a newsletter's article
// (#832): to the feed's Reply-To (rss.Feed.ReplyTo, which is From when the
// email had none), with the subject "Re: <title>". Only the address's
// addr-spec is used, escaped, so a Reply-To like a@x?bcc=y can't add
// fields; one that doesn't parse gives "", for no link.
func replyURL(replyTo, title string) string {
	addr, err := mail.ParseAddress(replyTo)
	if err != nil {
		return ""
	}
	// RFC 6068 wants spaces as %20: some mail apps show a + as is.
	subject := strings.ReplaceAll(url.Values{"subject": {"Re: " + title}}.Encode(), "+", "%20")
	u := url.URL{Scheme: "mailto", Opaque: url.PathEscape(addr.Address), RawQuery: subject}
	return u.String()
}
