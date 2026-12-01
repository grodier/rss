package discovery

import (
	"net/url"
	"strings"
	"testing"
)

// TestParsePageNewsletter checks the sign-up forms ParsePage recognizes,
// from made-up snippets in each platform's markup, and the forms it
// doesn't take for a newsletter.
func TestParsePageNewsletter(t *testing.T) {
	tests := []struct {
		name         string
		page         string // the page's address; https://example.com/ if ""
		html         string
		wantPlatform string // "" for no newsletter
		wantSignup   string
	}{
		{
			name:         "substack form on substack.com",
			page:         "https://alice.substack.com/",
			html:         `<form action="/api/v1/free?nojs=true" method="post"><input type="email" name="email"><button>Subscribe</button></form>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://alice.substack.com/subscribe",
		},
		{
			name:         "substack form on a custom domain",
			html:         `<form class="subscribe" action="https://www.example.com/api/v1/free" method="post"><input type="email" name="email"></form>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://www.example.com/subscribe",
		},
		{
			name: "subscribe link on a substack site",
			html: `<head><link rel="stylesheet" href="https://substackcdn.com/bundle/main.css"></head>
				<body><a href="/about">About</a><a href="/subscribe?utm_source=menu">Subscribe</a></body>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://example.com/subscribe",
		},
		{
			name: "subscribe link on a site whose scripts come from substack",
			html: `<script src="https://substackcdn.com/bundle/main.js"></script>
				<a href="https://example.com/subscribe">Subscribe</a>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://example.com/subscribe",
		},
		{
			name:         "subscribe link on another site isn't substack's",
			html:         `<a href="/subscribe">Subscribe</a>`,
			wantPlatform: "",
		},
		{
			name:         "a substack site's link to another substack",
			page:         "https://alice.substack.com/",
			html:         `<a href="https://bob.substack.com/subscribe">Bob's newsletter</a>`,
			wantPlatform: "",
		},
		{
			name:         "ghost members form",
			html:         `<form data-members-form="signup"><input data-members-email type="email" required><button>Subscribe</button></form>`,
			wantPlatform: NewsletterGhost,
			wantSignup:   "https://example.com/#/portal/signup",
		},
		{
			name:         "ghost portal link",
			html:         `<nav><a href="#/portal/signin">Sign in</a><a href="#/portal/signup/free">Subscribe</a></nav>`,
			wantPlatform: NewsletterGhost,
			wantSignup:   "https://example.com/#/portal/signup/free",
		},
		{
			name:         "buttondown embedded form",
			html:         `<form action="https://buttondown.com/api/emails/embed-subscribe/alice" method="post" target="popupwindow"><input type="email" name="email"></form>`,
			wantPlatform: NewsletterButtondown,
			wantSignup:   "https://buttondown.com/alice",
		},
		{
			name:         "buttondown form with no name",
			html:         `<form action="https://buttondown.com/api/emails/embed-subscribe/" method="post"></form>`,
			wantPlatform: NewsletterButtondown,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "beehiiv iframe",
			html:         `<iframe src="https://embeds.beehiiv.com/0c1d2e3f-aaaa-bbbb-cccc-1234567890ab?slim=true" data-test-id="beehiiv-embed" height="52"></iframe>`,
			wantPlatform: NewsletterBeehiiv,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "beehiiv form script",
			html:         `<script async src="https://subscribe-forms.beehiiv.com/embed.js"></script>`,
			wantPlatform: NewsletterBeehiiv,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "mailchimp embedded form",
			html:         `<form action="https://example.us21.list-manage.com/subscribe/post?u=abc123&amp;id=def456&amp;f_id=00aa" method="post" id="mc-embedded-subscribe-form"><input type="email" name="EMAIL"></form>`,
			wantPlatform: NewsletterMailchimp,
			wantSignup:   "https://example.us21.list-manage.com/subscribe?id=def456&u=abc123",
		},
		{
			name:         "mailchimp form without its list",
			html:         `<form action="https://example.us21.list-manage.com/subscribe/post" method="post"></form>`,
			wantPlatform: NewsletterMailchimp,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "kit form",
			html:         `<form action="https://app.kit.com/forms/1234567/subscriptions" class="seva-form formkit-form" method="post" data-sv-form="1234567"></form>`,
			wantPlatform: NewsletterKit,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "convertkit form",
			html:         `<form action="https://app.convertkit.com/forms/1234567/subscriptions" method="post"></form>`,
			wantPlatform: NewsletterKit,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "mailerlite embed",
			html:         `<div class="ml-embedded" data-form="AbCdEf"></div><script src="https://assets.mailerlite.com/js/universal.js" async></script>`,
			wantPlatform: NewsletterMailerLite,
			wantSignup:   "https://example.com/",
		},
		{
			name:         "mailerlite landing page link",
			html:         `<a href="https://landing.mailerlite.com/webforms/landing/x1y2z3">Get the newsletter</a>`,
			wantPlatform: NewsletterMailerLite,
			wantSignup:   "https://landing.mailerlite.com/webforms/landing/x1y2z3",
		},
		{
			name:         "the first form wins",
			html:         `<form action="https://buttondown.com/api/emails/embed-subscribe/alice"></form><form data-members-form></form>`,
			wantPlatform: NewsletterButtondown,
			wantSignup:   "https://buttondown.com/alice",
		},
		{
			name:         "an http sign-up URL is skipped",
			page:         "http://example.com/",
			html:         `<form data-members-form></form><form action="https://buttondown.com/api/emails/embed-subscribe/alice"></form>`,
			wantPlatform: NewsletterButtondown,
			wantSignup:   "https://buttondown.com/alice",
		},
		{
			name:         "a page that's only http has none",
			page:         "http://example.com/",
			html:         `<iframe src="https://embeds.beehiiv.com/0c1d2e3f"></iframe>`,
			wantPlatform: "",
		},
		{
			name:         "base href resolves the form",
			html:         `<base href="https://www.example.org/"><form action="/api/v1/free"></form>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://www.example.org/subscribe",
		},
		{
			name:         "substack form posting to substack.com",
			page:         "https://www.alice.example/",
			html:         `<form action="https://substack.com/api/v1/free" method="post"><input type="email" name="email"></form>`,
			wantPlatform: NewsletterSubstack,
			wantSignup:   "https://www.alice.example/subscribe",
		},
		{
			name: "a preconnect to substack's cdn doesn't make a substack site",
			html: `<link rel="preconnect" href="https://substackcdn.com"><script src="https://substackcdn.com/embed.js"></script>
				<a href="/subscribe">Subscribe to the paper</a>`,
			wantPlatform: "",
		},
		{
			name:         "ghost sign-in form isn't a sign-up",
			html:         `<form data-members-form="signin"><input data-members-email type="email"></form>`,
			wantPlatform: "",
		},
		{
			name:         "ghost subscribe form",
			html:         `<form data-members-form="subscribe"><input data-members-email type="email"></form>`,
			wantPlatform: NewsletterGhost,
			wantSignup:   "https://example.com/#/portal/signup",
		},
		{
			name:         "ghost portal link on the other spelling of the host",
			page:         "https://www.example.com/",
			html:         `<a href="https://example.com/#/portal/signup">Subscribe</a>`,
			wantPlatform: NewsletterGhost,
			wantSignup:   "https://example.com/#/portal/signup",
		},
		{
			name:         "a portal link is the page's, whatever base says",
			html:         `<base href="https://cdn.example.net/"><a href="#/portal/signup">Subscribe</a>`,
			wantPlatform: NewsletterGhost,
			wantSignup:   "https://example.com/#/portal/signup",
		},
		{
			name: "the site's own form wins over a link to someone else's",
			html: `<article><a href="https://landing.mailerlite.com/webforms/landing/bob">Bob's newsletter</a></article>
				<footer><form action="https://buttondown.com/api/emails/embed-subscribe/alice" method="post"></form></footer>`,
			wantPlatform: NewsletterButtondown,
			wantSignup:   "https://buttondown.com/alice",
		},
		{
			name: "contact form",
			html: `<form action="/contact" method="post"><input type="email" name="email"><textarea name="message"></textarea><button>Send</button></form>
				<form action="https://formspree.io/f/abcd" method="post"><input type="email" name="email"></form>`,
			wantPlatform: "",
		},
		{
			name:         "search form",
			html:         `<form action="/search" method="get" role="search"><input type="search" name="q"></form><form action="https://duckduckgo.com/"><input name="q"></form>`,
			wantPlatform: "",
		},
		{
			name:         "a link to a platform isn't a form",
			html:         `<a href="https://buttondown.com/api/emails/embed-subscribe/alice">x</a><a href="https://substack.com/api/v1/free">y</a><a href="https://embeds.beehiiv.com/x">z</a>`,
			wantPlatform: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := tt.page
			if page == "" {
				page = "https://example.com/"
			}
			pageURL, err := url.Parse(page)
			if err != nil {
				t.Fatal(err)
			}
			got := ParsePage(pageURL, []byte(tt.html)).Newsletter
			if tt.wantPlatform == "" {
				if got != nil {
					t.Fatalf("Newsletter = %+v, want nil", *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("Newsletter = nil, want %s %s", tt.wantPlatform, tt.wantSignup)
			}
			if got.Platform != tt.wantPlatform || got.SignupURL != tt.wantSignup {
				t.Errorf("Newsletter = %s %s, want %s %s", got.Platform, got.SignupURL, tt.wantPlatform, tt.wantSignup)
			}
		})
	}
}

func TestParsePageNewsletterSignupCut(t *testing.T) {
	pageURL, _ := url.Parse("https://example.com/")
	long := strings.Repeat("a", 3000)
	got := ParsePage(pageURL, []byte(`<a href="https://landing.mailerlite.com/webforms/landing/`+long+`">x</a>`)).Newsletter
	if got == nil {
		t.Fatal("Newsletter = nil")
	}
	if len(got.SignupURL) != signupURLMax || !strings.HasPrefix(got.SignupURL, "https://landing.mailerlite.com/") {
		t.Errorf("SignupURL is %d bytes (%.40q…), want %d", len(got.SignupURL), got.SignupURL, signupURLMax)
	}
}

func TestMayBeSignupLink(t *testing.T) {
	for _, href := range []string{"/subscribe", "https://Example.com/SUBSCRIBE?x", "#/portal/signup", "https://landing.mailerlite.com/webforms/landing/x"} {
		if !mayBeSignupLink(href) {
			t.Errorf("mayBeSignupLink(%q) = false", href)
		}
	}
	for _, href := range []string{"/about", "https://example.com/2024/05/post", "#top", ""} {
		if mayBeSignupLink(href) {
			t.Errorf("mayBeSignupLink(%q) = true", href)
		}
	}
}

func TestSendsFeedPosts(t *testing.T) {
	for _, p := range []string{NewsletterSubstack, NewsletterGhost, NewsletterButtondown, NewsletterBeehiiv} {
		if !SendsFeedPosts(p) {
			t.Errorf("SendsFeedPosts(%q) = false", p)
		}
	}
	for _, p := range []string{NewsletterMailchimp, NewsletterKit, NewsletterMailerLite, ""} {
		if SendsFeedPosts(p) {
			t.Errorf("SendsFeedPosts(%q) = true", p)
		}
	}
}

func TestNewsletterPlatformName(t *testing.T) {
	for p, want := range map[string]string{
		NewsletterSubstack: "Substack", NewsletterGhost: "Ghost", NewsletterButtondown: "Buttondown", NewsletterBeehiiv: "beehiiv",
		NewsletterMailchimp: "Mailchimp", NewsletterKit: "Kit", NewsletterMailerLite: "MailerLite", "other": "",
	} {
		if got := NewsletterPlatformName(p); got != want {
			t.Errorf("NewsletterPlatformName(%q) = %q, want %q", p, got, want)
		}
	}
}
