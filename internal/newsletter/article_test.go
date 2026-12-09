package newsletter

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/rss"
)

func TestViewOnlineURL(t *testing.T) {
	if got, want := ViewOnlineURL(load(t, "view-online.eml")), "https://news.example.com/p/issue-42?utm_source=email"; got != want {
		t.Errorf("ViewOnlineURL = %q, want %q", got, want)
	}
	// Links, but none that reads like a view-online link.
	if got := ViewOnlineURL(load(t, "confirmation.eml")); got != "" {
		t.Errorf("ViewOnlineURL without one = %q, want none", got)
	}
	for _, text := range []string{"View online", "Read online", "View in browser", "View in your browser", "View this email in your browser",
		"READ THIS ISSUE ONLINE", "View this post on the web", "Web version", "Read online →"} {
		e := rss.Email{HTML: `<a href="https://example.com/p">` + text + `</a>`}
		if ViewOnlineURL(e) == "" {
			t.Errorf("%q isn't read as a view-online link", text)
		}
	}
	for _, html := range []string{
		`<a href="http://example.com/p">View online</a>`, // not https
		`<a href="https://example.com/p">Unsubscribe</a>`,
		`https://example.com/p View online`, // a bare URL has no text
		// A sentence that mentions a browser or being online isn't one.
		`<a href="https://example.com/p">Open the app in your browser to unsubscribe</a>`,
		`<a href="https://example.com/p">Read our privacy policy online</a>`,
	} {
		if got := ViewOnlineURL(rss.Email{HTML: html}); got != "" {
			t.Errorf("ViewOnlineURL(%q) = %q, want none", html, got)
		}
	}
}

func TestFirstImage(t *testing.T) {
	// The 1×1 pixel, the 2 px spacer and the relative image are skipped.
	if got, want := FirstImage(load(t, "view-online.eml")), "https://news.example.com/images/cover.jpg"; got != want {
		t.Errorf("FirstImage = %q, want %q", got, want)
	}
	tests := []struct{ html, want string }{
		{`<img src="https://e.example/a.png">`, "https://e.example/a.png"}, // no sizes: kept
		{`<img src="https://e.example/a.png" width="4" height="4">`, "https://e.example/a.png"},
		{`<img src="https://e.example/a.png" width="3">`, ""},
		{`<img src="https://e.example/a.png" height="0px">`, ""},
		{`<img src="https://e.example/a.png" style="height:1px">`, ""},
		{`<img src="https://e.us1.list-manage.com/track/open.php?u=a"><img src="https://e.example/b.png">`, "https://e.example/b.png"}, // an unsized open pixel
		{`<img src="https://e.example/spacer.gif" width="20"><img src="https://e.example/b.png">`, "https://e.example/b.png"},
		{`<img src="data:image/gif;base64,R0lG">`, ""},
		{`<p>No images.</p>`, ""},
	}
	for _, tt := range tests {
		if got := FirstImage(rss.Email{HTML: tt.html}); got != tt.want {
			t.Errorf("FirstImage(%q) = %q, want %q", tt.html, got, tt.want)
		}
	}
}

func TestExcerpt(t *testing.T) {
	// The first paragraph with text, its entities decoded and its spaces
	// collapsed.
	if got, want := Excerpt(load(t, "view-online.eml")), "This week, a long read about & reading slowly."; got != want {
		t.Errorf("Excerpt = %q, want %q", got, want)
	}
	// A text email is wrapped in paragraphs by Parse.
	if got, want := Excerpt(load(t, "text-only.eml")), "Un café <noir>. Second line."; got != want {
		t.Errorf("Excerpt(text) = %q, want %q", got, want)
	}
	// The preheader comes first: the sender wrote it as the preview.
	if got, want := Excerpt(rss.Email{HTML: `<div style="display:none">Preview &zwnj;&nbsp;&zwnj;</div><p>First paragraph.</p>`}), "Preview"; got != want {
		t.Errorf("Excerpt(preheader) = %q, want %q", got, want)
	}
	// No paragraphs: the first line of text.
	if got, want := Excerpt(rss.Email{HTML: "<div>\n<span>  First line </span><br>Second</div>"}), "First line"; got != want {
		t.Errorf("Excerpt(no paragraphs) = %q, want %q", got, want)
	}
	// Inline tags join their text as written; a <br> is a space.
	if got, want := Excerpt(rss.Email{HTML: `<p><b>S</b>ubstack is <a href="x">here</a>.<br>Next</p>`}), "Substack is here. Next"; got != want {
		t.Errorf("Excerpt(inline tags) = %q, want %q", got, want)
	}
	long := Excerpt(rss.Email{HTML: "<p>" + strings.Repeat("word ", 200) + "</p>"})
	if n := utf8.RuneCountInString(long); n > ingest.ExcerptLen+1 || !strings.HasSuffix(long, "…") {
		t.Errorf("a long excerpt is %d runes (%q…), want at most %d and an ellipsis", n, long[:20], ingest.ExcerptLen+1)
	}
}

func TestArticle(t *testing.T) {
	received := time.Date(2026, 11, 28, 7, 30, 0, 0, time.FixedZone("x", -5*3600))
	a := article(load(t, "view-online.eml"), received)
	if a.ExternalID != "<issue-42@news.example.com>" {
		t.Errorf("ExternalID = %q, want the Message-ID", a.ExternalID)
	}
	if a.Title != "Issue 42: the long read" || a.URL != "https://news.example.com/p/issue-42?utm_source=email" {
		t.Errorf("Title, URL = %q, %q", a.Title, a.URL)
	}
	if want := ingest.CanonicalURL(a.URL); a.CanonicalURL != want || a.CanonicalURL == a.URL {
		t.Errorf("CanonicalURL = %q, want %q (tracking parameters dropped)", a.CanonicalURL, want)
	}
	if !a.PublishedAt.Equal(received) || a.PublishedAt.Location() != time.UTC {
		t.Errorf("PublishedAt = %v, want the time received, in UTC", a.PublishedAt)
	}
	if a.ImageURL == "" || a.Excerpt == "" || !strings.Contains(a.Content, "long read") || len(a.Authors) != 0 {
		t.Errorf("article = %+v", a)
	}

	// Without a Message-ID: a hash of what the email says, the same for a
	// replay and different for another email.
	e := load(t, "view-online.eml")
	e.MessageID = ""
	id := article(e, received).ExternalID
	if !strings.HasPrefix(id, "sha256:") || article(e, received.Add(time.Hour)).ExternalID != id {
		t.Errorf("ExternalID without a Message-ID = %q, want a hash that ignores the time received", id)
	}
	e.Subject = "Another issue"
	if article(e, received).ExternalID == id {
		t.Error("two different emails share an external ID")
	}
}

func TestFeedTitle(t *testing.T) {
	e := load(t, "view-online.eml")
	if got := feedTitle(e, Newsletter); got != "Example Weekly" {
		t.Errorf("FeedTitle = %q, want From's display name", got)
	}
	e.FromName = ""
	if got := feedTitle(e, Newsletter); got != "Example Weekly" {
		t.Errorf("FeedTitle without a display name = %q, want List-Id's description", got)
	}
	e.ListName = ""
	if got := feedTitle(e, Newsletter); got != "news.example.com" {
		t.Errorf("FeedTitle without either = %q, want From's domain", got)
	}
	// A manual forward: the forwarded sender's domain, not the reader's name.
	if got := feedTitle(load(t, "manual-forward.eml"), ManualForward); got != "news.example.org" {
		t.Errorf("FeedTitle of a manual forward = %q, want the forwarded sender's domain", got)
	}
}

func TestUnsubscribe(t *testing.T) {
	e := load(t, "view-online.eml")
	// The https entry, after the mailto: one.
	if got := unsubscribeURL(e); got != "https://news.example.com/u/abc123" {
		t.Errorf("UnsubscribeURL = %q", got)
	}
	if !oneClickUnsubscribe(e) {
		t.Error("OneClickUnsubscribe = false, want true")
	}
	for _, tt := range []struct {
		list, post, url string
		oneClick        bool
	}{
		{"<mailto:u@example.com>", "List-Unsubscribe=One-Click", "", false},
		{"<http://example.com/u>", "", "", false},
		{"<https://example.com/u>", "", "https://example.com/u", false},
		{"https://example.com/u", "List-Unsubscribe=One-Click", "", false}, // not in <…>
	} {
		e := rss.Email{ListUnsubscribe: tt.list, ListUnsubscribePost: tt.post}
		if got := unsubscribeURL(e); got != tt.url {
			t.Errorf("unsubscribeURL(%q) = %q, want %q", tt.list, got, tt.url)
		}
		if got := oneClickUnsubscribe(e); got != tt.oneClick {
			t.Errorf("oneClickUnsubscribe(%q, %q) = %v", tt.list, tt.post, got)
		}
	}
}

func TestNoteHoldsNoText(t *testing.T) {
	e := load(t, "view-online.eml")
	got := note(e, Pass, Newsletter, true)
	if strings.Contains(got, e.Subject) || strings.Contains(got, "long read") {
		t.Errorf("the note %q holds the email's subject or body", got)
	}
	if !strings.Contains(got, `list-id="weekly.news.example.com"`) || !strings.Contains(got, "verdict=pass") {
		t.Errorf("note = %q", got)
	}
}

func TestParseListName(t *testing.T) {
	if got := load(t, "view-online.eml").ListName; got != "Example Weekly" {
		t.Errorf("ListName = %q, want the unquoted description", got)
	}
	if got := load(t, "list-id-other.eml").ListName; got != "" {
		t.Errorf("ListName without a description = %q", got)
	}
}

func TestPostURL(t *testing.T) {
	tests := []struct{ link, want string }{
		// Buttondown's, and untracked Ghost's and beehiiv's, are the post's.
		{"https://buttondown.com/field/archive/issue-3/", "https://buttondown.com/field/archive/issue-3/"},
		{"https://news.example.com/p/issue-42?utm_source=email", "https://news.example.com/p/issue-42?utm_source=email"},
		{"https://news.example.com/p/a?utm_medium=newsletter&_bhlid=abc123", "https://news.example.com/p/a?utm_medium=newsletter"},
		// Substack: a personal token and referral go, as does an open. link.
		{"https://field.substack.com/p/notes?r=2ab&token=eyJ&utm_campaign=post", "https://field.substack.com/p/notes"},
		{"https://open.substack.com/pub/Field/p/notes?r=2ab&utm_medium=email", "https://field.substack.com/p/notes"},
		{"https://substack.com/app-link/post?publication_id=1&post_id=2&token=eyJ", ""},
		{"https://open.substack.com/pub/field", ""},
		// Mailchimp's archive, without the subscriber.
		{"https://mailchi.mp/example/issue-7?e=4f2a", "https://mailchi.mp/example/issue-7"},
		{"https://us1.campaign-archive.com/?u=1&id=2&e=4f2a", "https://us1.campaign-archive.com/?u=1&id=2"},
		// Anywhere: a token goes, and the other parameters keep their order.
		{"https://example.com/post?b=2&token=x&a=1", "https://example.com/post?b=2&a=1"},
		// Tracking redirects name no post, and stay as they are.
		{"https://news.example.com/r/7f3a?m=1b2c", "https://news.example.com/r/7f3a?m=1b2c"},
		{"https://link.mail.beehiiv.com/ss/c/u001.xyz", "https://link.mail.beehiiv.com/ss/c/u001.xyz"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := PostURL(tt.link); got != tt.want {
			t.Errorf("PostURL(%q) = %q, want %q", tt.link, got, tt.want)
		}
	}
}
