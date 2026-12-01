package discovery

import (
	"net/url"
	"strings"

	"github.com/grodier/rss/internal/textcut"
	"golang.org/x/net/html/atom"
)

// NewsletterForm is a newsletter sign-up form ParsePage recognized on a
// page.
type NewsletterForm struct {
	Platform  string // one of the Newsletter… platforms
	SignupURL string // absolute https: the platform's hosted sign-up page when it can be worked out from the form, else the page with the form; at most signupURLMax bytes
}

// The newsletter platforms whose sign-up forms ParsePage recognizes.
const (
	NewsletterSubstack   = "substack"
	NewsletterGhost      = "ghost"
	NewsletterButtondown = "buttondown"
	NewsletterBeehiiv    = "beehiiv"
	NewsletterMailchimp  = "mailchimp"
	NewsletterKit        = "kit"
	NewsletterMailerLite = "mailerlite"
)

// SendsFeedPosts reports whether a newsletter on platform sends the posts
// its site's feed carries: Substack, Ghost, Buttondown and beehiiv publish
// a newsletter's posts as the site's feed. It's a rule about platforms, not
// about anyone's mail.
func SendsFeedPosts(platform string) bool {
	switch platform {
	case NewsletterSubstack, NewsletterGhost, NewsletterButtondown, NewsletterBeehiiv:
		return true
	}
	return false
}

// NewsletterPlatformName is platform's name as readers know it
// ("Mailchimp"), or "" for a platform ParsePage doesn't recognize.
func NewsletterPlatformName(platform string) string {
	switch platform {
	case NewsletterSubstack:
		return "Substack"
	case NewsletterGhost:
		return "Ghost"
	case NewsletterButtondown:
		return "Buttondown"
	case NewsletterBeehiiv:
		return "beehiiv"
	case NewsletterMailchimp:
		return "Mailchimp"
	case NewsletterKit:
		return "Kit"
	case NewsletterMailerLite:
		return "MailerLite"
	}
	return ""
}

// signupURLMax is how many bytes of a sign-up URL ParsePage keeps.
const signupURLMax = 2048

// newsletterRef is a URL in a page that may be a sign-up form's, before
// it's resolved against the document's base URL.
type newsletterRef struct {
	tag  atom.Atom // form (its action), a (href), iframe (src) or script (src)
	href string
	// ghostForm is Ghost's sign-up form, a <form data-members-form> whose
	// value is "signup", "subscribe" or empty (not "signin"), whose action
	// is empty.
	ghostForm bool
}

// isGhostSignup reports whether a form's data-members-form value, present
// when ok, makes it Ghost's sign-up form rather than its sign-in form.
func isGhostSignup(value string, ok bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "signup", "subscribe":
		return ok
	}
	return false
}

// mayBeSignupLink reports whether a link's href could be one that
// recognizeForm takes, so ParsePage keeps only those of a page's many
// links: a /subscribe page, Ghost's #/portal/signup, or a MailerLite
// landing page.
func mayBeSignupLink(href string) bool {
	h := strings.ToLower(href)
	return strings.Contains(h, "subscribe") || strings.Contains(h, "portal/signup") || strings.Contains(h, "landing.mailerlite.com")
}

// newsletterForm returns the first of refs that is a recognized sign-up
// form whose sign-up URL is absolute https, or nil. Forms, iframes and
// scripts come before links: an embed on the page is the site's own, while
// a link may be to someone else's newsletter (a post recommending one).
// pageURL is the page's own address, the sign-up URL when the platform's
// own page can't be worked out; base is the document's base URL;
// substackSite says the page is on Substack (its host, or its bundles on
// substackcdn.com), where a /subscribe link on its own host is the sign-up
// page.
func newsletterForm(pageURL, base *url.URL, refs []newsletterRef, substackSite bool) *NewsletterForm {
	page := *pageURL
	page.Fragment, page.RawFragment = "", ""
	for _, links := range []bool{false, true} {
		for _, ref := range refs {
			if (ref.tag == atom.A) != links {
				continue
			}
			platform, signup := recognizeForm(&page, base, ref, substackSite)
			if platform == "" || signup == nil || signup.Scheme != "https" || signup.Host == "" {
				continue
			}
			return &NewsletterForm{Platform: platform, SignupURL: textcut.Bytes(signup.String(), signupURLMax)}
		}
	}
	return nil
}

// recognizeForm returns ref's platform and sign-up URL, or "" if ref isn't
// a sign-up form ParsePage recognizes.
func recognizeForm(page, base *url.URL, ref newsletterRef, substackSite bool) (string, *url.URL) {
	if ref.ghostForm {
		return NewsletterGhost, resolveHref(page, "#/portal/signup")
	}
	// A link to a part of the page (Ghost's "#/portal/signup") is the
	// page's, whatever <base> says.
	from := base
	if strings.HasPrefix(strings.TrimSpace(ref.href), "#") {
		from = page
	}
	u := resolveHref(from, ref.href)
	if u == nil {
		return "", nil
	}
	host := strings.ToLower(u.Hostname())
	path := strings.TrimSuffix(u.Path, "/")
	embed := ref.tag == atom.Form || ref.tag == atom.Iframe || ref.tag == atom.Script
	sameHost := strings.TrimPrefix(host, "www.") == strings.TrimPrefix(strings.ToLower(page.Hostname()), "www.")

	switch {
	// Substack's form posts to /api/v1/free on the publication's domain,
	// or on substack.com itself, whose /subscribe isn't the publication's:
	// its sign-up page is then /subscribe on the page's host.
	case ref.tag == atom.Form && path == "/api/v1/free":
		if host == "substack.com" || host == "www.substack.com" {
			return NewsletterSubstack, &url.URL{Scheme: page.Scheme, Host: page.Host, Path: "/subscribe"}
		}
		return NewsletterSubstack, &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/subscribe"}
	case ref.tag == atom.A && substackSite && sameHost && path == "/subscribe":
		return NewsletterSubstack, &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/subscribe"}

	// Ghost's Portal opens from a #/portal/signup link on the site.
	case ref.tag == atom.A && sameHost && strings.HasPrefix(u.Fragment, "/portal/signup"):
		return NewsletterGhost, u

	// Buttondown's embedded form posts to
	// /api/emails/embed-subscribe/<name>; its sign-up page is /<name>.
	case embed && (host == "buttondown.com" || host == "buttondown.email") && strings.HasPrefix(path+"/", "/api/emails/embed-subscribe/"):
		name := strings.TrimPrefix(path+"/", "/api/emails/embed-subscribe/")
		name = strings.TrimSuffix(name, "/")
		if name == "" || strings.Contains(name, "/") {
			return NewsletterButtondown, page
		}
		return NewsletterButtondown, &url.URL{Scheme: "https", Host: "buttondown.com", Path: "/" + name}

	// beehiiv's embeds name the publication by an ID, not its page.
	case embed && (host == "embeds.beehiiv.com" || host == "subscribe-forms.beehiiv.com"):
		return NewsletterBeehiiv, page

	// Mailchimp's embedded form posts to <dc>.list-manage.com/subscribe/post
	// with the account (u) and list (id); its hosted form is /subscribe
	// with the same two.
	case embed && hostIs(host, "list-manage.com") && (path == "/subscribe/post" || path == "/subscribe/post-json"):
		q := u.Query()
		if q.Get("u") == "" || q.Get("id") == "" {
			return NewsletterMailchimp, page
		}
		hosted := url.Values{"u": {q.Get("u")}, "id": {q.Get("id")}}
		return NewsletterMailchimp, &url.URL{Scheme: "https", Host: u.Host, Path: "/subscribe", RawQuery: hosted.Encode()}

	// Kit (formerly ConvertKit) names a form by an ID, not its page.
	case embed && (host == "app.kit.com" || hostIs(host, "convertkit.com")) && strings.HasPrefix(path, "/forms/"):
		return NewsletterKit, page

	// MailerLite: its embed's assets, or a hosted landing page, which is
	// the sign-up page when it's linked or framed.
	case embed && host == "assets.mailerlite.com":
		return NewsletterMailerLite, page
	case host == "landing.mailerlite.com" && (ref.tag == atom.A || ref.tag == atom.Iframe):
		return NewsletterMailerLite, u
	case host == "landing.mailerlite.com" && embed:
		return NewsletterMailerLite, page
	}
	return "", nil
}

// hostIs reports whether host is domain or a subdomain of it.
func hostIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// isSubstackAsset reports whether href, a script's or a link's, is one of
// the bundles a Substack publication's own pages load from Substack's CDN
// (substackcdn.com/bundle/…), not a preconnect to it or an embedded post's
// assets.
func isSubstackAsset(href string) bool {
	u, err := url.Parse(strings.TrimSpace(href))
	return err == nil && hostIs(strings.ToLower(u.Hostname()), "substackcdn.com") && strings.HasPrefix(u.Path, "/bundle/")
}
