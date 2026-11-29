package sanitize

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var update = flag.Bool("update", false, "rewrite testdata/email/*.golden.html")

// emailFixtures are the made-up newsletters in testdata/email, one per
// platform, with the subject each would be sent with.
var emailFixtures = []struct{ name, subject string }{
	{"substack", "The seals came back early"},
	{"ghost", "The coast sleeper returns"},
	{"beehiiv", "Cover crops after a wet spring"},
	{"buttondown", "One index"},
	{"mailchimp", "Riverside Library: December events"},
	{"kit", "The slow sketchbook"},
}

func TestEmailFixtures(t *testing.T) {
	for _, f := range emailFixtures {
		t.Run(f.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "email", f.name+".html"))
			if err != nil {
				t.Fatal(err)
			}
			got := pretty(t, string(Email(string(raw), f.subject).HTML))
			golden := filepath.Join("testdata", "email", f.name+".golden.html")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/sanitize -run TestEmailFixtures -update)", err)
			}
			if got != string(want) {
				t.Errorf("Email(%s) differs from %s (run with -update and review the diff):\n%s", f.name, golden, got)
			}
		})
	}
}

// pretty returns the HTML s with a line break before each block, so golden
// files diff by block.
func pretty(t *testing.T, s string) string {
	t.Helper()
	for _, tag := range []string{"<p>", "<p ", "<h2", "<h3", "<h4", "<ul>", "<ol>", "<li>", "<figure", "<blockquote", "<table", "<tr>", "<pre", "<hr", "<aside", "<details", "<summary", "<div"} {
		s = strings.ReplaceAll(s, tag, "\n"+tag)
	}
	return strings.TrimLeft(s, "\n") + "\n"
}

func email(raw string) string {
	return string(Email(raw, "").HTML)
}

func TestEmailHidden(t *testing.T) {
	styles := []string{
		"display:none", "DISPLAY: none !important", "visibility:hidden",
		"max-height:0", "max-height:0px", "opacity:0", "font-size:0", "font-size:0px",
		"max-height:0em", "font-size:0.0rem", "max-height:0%",
	}
	for _, style := range styles {
		raw := `<div style="` + style + `">Secret preview</div><p>Body.</p>`
		if got := email(raw); strings.Contains(got, "Secret") || !strings.Contains(got, "Body.") {
			t.Errorf("style %q: Email = %q, want the element removed", style, got)
		}
		if got := Preheader(raw); got != "Secret preview" {
			t.Errorf("style %q: Preheader = %q, want %q", style, got, "Secret preview")
		}
	}
	if got := email(`<p hidden>Secret</p><p>Body.</p>`); strings.Contains(got, "Secret") {
		t.Errorf("hidden attribute: Email = %q", got)
	}

	// Not hidden: a row that zeroes its font size between columns that set
	// it again, and an element hidden only in Outlook.
	kept := []string{
		`<div style="font-size:0"><div style="font-size:16px">Column</div></div>`,
		`<div style="mso-hide:all">Column</div>`,
		`<div style="opacity:0.9">Column</div>`,
	}
	for _, raw := range kept {
		if got := email(raw); !strings.Contains(got, "Column") {
			t.Errorf("Email(%q) = %q, want the text kept", raw, got)
		}
	}
}

func TestPreheader(t *testing.T) {
	tests := []struct{ raw, want string }{
		{`<span style="display:none">  Plus:   three   things &zwnj;&nbsp;&#847;&zwnj;&nbsp;&#847;</span>`, "Plus: three things"},
		{`<div style="display:none">&zwnj;&nbsp;</div><div style="display:none">Second</div>`, "Second"},
		{`<html><head><title>Not this</title></head><body><p>Visible.</p></body></html>`, ""},
		{`<div style="display:none"><b>Bold</b> text</div>`, "Bold text"},
	}
	for _, tt := range tests {
		if got := Preheader(tt.raw); got != tt.want {
			t.Errorf("Preheader(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestIsTrackingPixel(t *testing.T) {
	tests := []struct {
		img  string
		want bool
	}{
		{`<img src="https://e.example/p.gif" width="1" height="1">`, true},
		{`<img src="https://e.example/p.gif" width="3" height="3">`, true},
		{`<img src="https://e.example/p.gif" width="4" height="4">`, false},
		{`<img src="https://e.example/p.gif" style="width:1px!important;height:1px!important">`, true},
		{`<img src="https://e.example/p.gif" width="600" height="2">`, true}, // a spacer line
		{`<img src="https://e.example/images/spacer.gif" width="20" height="20">`, true},
		{`<img src="https://e.example/p.gif" width="100%">`, false},
		{`<img src="https://e.us1.list-manage.com/track/open.php?u=a&id=b">`, true},
		{`<img src="https://eotrx.substackcdn.com/open?token=x">`, true},
		{`<img src="https://open.kit-mail3.com/abc">`, true},
		{`<img src="https://e.us1.list-manage.com/track/open.php?u=a" width="600">`, false}, // sized: a picture
		{`<img src="https://e.example/photo.jpg">`, false},
	}
	for _, tt := range tests {
		n, err := html.Parse(strings.NewReader(tt.img))
		if err != nil {
			t.Fatal(err)
		}
		img := find(n, "img")
		if got := IsTrackingPixel(img.Attr); got != tt.want {
			t.Errorf("IsTrackingPixel(%s) = %v, want %v", tt.img, got, tt.want)
		}
		if got := strings.Contains(email(tt.img+"<p>Text.</p>"), "<img"); got == tt.want {
			t.Errorf("Email(%s) keeps the image = %v, want %v", tt.img, got, !tt.want)
		}
	}
}

// find returns the first element named tag under n.
func find(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := find(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func TestEmailURLs(t *testing.T) {
	got := email(`<p><a href="/settings/delete">Delete</a> <a href="#top">Top</a> <a href="javascript:alert(1)">JS</a></p>` +
		`<p><img src="logo.png" alt="Logo"><img src="cid:part1" alt="Inline"></p>` +
		`<p><a href="https://example.com/a">Web</a> <a href="mailto:editor@example.com">Mail</a></p>` +
		`<p><img src="https://example.com/photo.jpg" alt="Photo" width="600"></p>`)
	for _, gone := range []string{"/settings/delete", "#top", "javascript", "logo.png", "cid:"} {
		if strings.Contains(got, gone) {
			t.Errorf("Email kept %q: %s", gone, got)
		}
	}
	for _, kept := range []string{"Delete", "Top", "JS", `href="https://example.com/a"`, `href="mailto:editor@example.com"`, `src="https://example.com/photo.jpg"`} {
		if !strings.Contains(got, kept) {
			t.Errorf("Email lost %q: %s", kept, got)
		}
	}
}

func TestEmailLayoutTables(t *testing.T) {
	// Nested layout tables become their content, in order.
	got := email(`<table><tr><td><table><tr><td><h2>One</h2></td></tr></table></td></tr>` +
		`<tr><td>Two <b>bold</b></td><td><table><tr><td><p>Three</p></td></tr></table></td></tr></table>`)
	if strings.Contains(got, "<table") || strings.Contains(got, "<td") {
		t.Errorf("layout table kept: %s", got)
	}
	if one, two, three := strings.Index(got, "One"), strings.Index(got, "Two"), strings.Index(got, "Three"); one < 0 || one > two || two > three {
		t.Errorf("content out of order: %s", got)
	}
	if !strings.Contains(got, "<p>Two <b>bold</b></p>") {
		t.Errorf("a cell's text isn't a paragraph: %s", got)
	}

	// A table with a <th>, or with rows of two or more text cells, is data.
	for _, raw := range []string{
		`<table><tr><th>Name</th></tr><tr><td>Ada</td></tr></table>`,
		`<table><tr><td>Seat</td><td>£39</td></tr><tr><td>Cabin</td><td>£89</td></tr></table>`,
	} {
		if got := email(raw); !strings.Contains(got, "<table>") || !strings.Contains(got, "<td>") {
			t.Errorf("Email(%q) = %q, want the data table kept", raw, got)
		}
	}
}

func TestEmailUnwrapsCenterAndFont(t *testing.T) {
	got := email(`<center><p><font face="Georgia" color="red">Hello</font> there</p></center>`)
	if got != "<p>Hello there</p>" {
		t.Errorf("Email = %q, want %q", got, "<p>Hello there</p>")
	}
}

func TestEmailDropsBlanks(t *testing.T) {
	got := email(`<table><tr><td>&nbsp;</td><td>&zwnj;</td></tr><tr><td><p>&nbsp;</p><p>Text</p><p> &#847; </p></td></tr></table>`)
	if got != "<p>Text</p>" {
		t.Errorf("Email = %q, want only the paragraph with text", got)
	}
}

func TestEmailButtonLink(t *testing.T) {
	got := email(`<table><tr><td style="background:#2BAADF;padding:15px"><a href="https://example.com/events" style="color:#fff;font-weight:bold">See all events</a></td></tr></table>`)
	if !strings.Contains(got, `<a href="https://example.com/events"`) || !strings.Contains(got, "See all events</a>") || strings.Contains(got, "style") {
		t.Errorf("Email = %q, want a plain link with its text", got)
	}
}

func TestEmailTitle(t *testing.T) {
	// The subject repeated after the header goes; text that only mentions it
	// stays.
	got := string(Email(`<p><a href="https://e.example/">View online</a></p><h1>Issue 4</h1><p>Body.</p>`, "Issue 4").HTML)
	if strings.Contains(got, "Issue 4") || !strings.Contains(got, "View online") {
		t.Errorf("Email = %q, want the repeated title dropped", got)
	}
	got = string(Email(`<p>Issue 4 is late, sorry.</p><p>Body.</p>`, "Issue 4").HTML)
	if !strings.Contains(got, "Issue 4 is late") {
		t.Errorf("Email = %q, want the sentence kept", got)
	}
}

func TestEmailDocument(t *testing.T) {
	got := email(`<!DOCTYPE html><html><head><title>Subject</title><style>p{color:red}</style><meta charset="utf-8"></head>` +
		`<body><!--[if mso]><table><tr><td>Outlook only</td></tr></table><![endif]--><p>Body.</p></body></html>`)
	if got != "<p>Body.</p>" {
		t.Errorf("Email = %q, want only the body's paragraph", got)
	}
}

func TestEmailFooter(t *testing.T) {
	// Where each fixture's footer starts ("" for a row of icons), and the
	// last text before it.
	starts := map[string][2]string{
		"substack":   {"Share", "Subscribe now"},
		"ghost":      {"Night Trains, Weekly © 2026", "Join the discussion"},
		"beehiiv":    {"Share Field Notes", "— Ade"},
		"buttondown": {"You're receiving this", "Appendix"},
		"mailchimp":  {"", "See all events"},
		"kit":        {"12 Example Road", "Draw something small today"},
	}
	for _, f := range emailFixtures {
		raw, err := os.ReadFile(filepath.Join("testdata", "email", f.name+".html"))
		if err != nil {
			t.Fatal(err)
		}
		root, err := cleanTree(string(raw), f.subject)
		if err != nil {
			t.Fatal(err)
		}
		foot := footer(root)
		if len(foot) == 0 {
			t.Errorf("%s: no footer", f.name)
			continue
		}
		want := starts[f.name]
		first := visibleText(textContent(foot[0]))
		if foot[0].DataAtom != atom.Hr && !strings.HasPrefix(first, want[0]) {
			t.Errorf("%s: footer starts with %q, want %q", f.name, first, want[0])
		}
		if prev := foot[0].PrevSibling; prev == nil || !strings.Contains(textContent(prev), want[1]) {
			t.Errorf("%s: the block before the footer isn't the one with %q", f.name, want[1])
		}
	}

	// No unsubscribe, or nothing before it: no footer.
	for _, raw := range []string{`<p>One.</p><p>Two.</p>`, `<p>Unsubscribe here.</p>`} {
		root, _ := parse(raw)
		if foot := footer(root); foot != nil {
			t.Errorf("footer(%q) = %d blocks, want none", raw, len(foot))
		}
	}
}

func TestEmailSplitsBreaks(t *testing.T) {
	tests := []struct{ raw, want string }{
		{`<p>One.<br><br>Two.</p>`, "<p>One.</p><p>Two.</p>"},
		{`<p>One.<br> <br><br>Two <b>bold</b>.<br><br>Three.</p>`, "<p>One.</p><p>Two <b>bold</b>.</p><p>Three.</p>"},
		{`<p>Line one<br>line two</p>`, "<p>Line one<br/>line two</p>"},
		{`<p>Trailing.<br><br></p>`, "<p>Trailing.</p>"},
	}
	for _, tt := range tests {
		if got := email(tt.raw); got != tt.want {
			t.Errorf("Email(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestEmailBlockLinks(t *testing.T) {
	// A card that is one link: the link stays on its title, its other
	// blocks become plain paragraphs.
	got := email(`<p>Read this:</p><a href="https://e.example/post"><div><p>Title</p><p>Description.</p></div><div><img src="https://e.example/t.jpg" width="160" height="120" alt=""></div></a>`)
	want := `<p>Read this:</p><p><a href="https://e.example/post" rel="nofollow noreferrer noopener" target="_blank">Title</a></p><p>Description.</p><p><img src="https://e.example/t.jpg" width="160" height="120" alt="" loading="lazy" referrerpolicy="no-referrer"/></p>`
	if got != want {
		t.Errorf("Email = %q, want %q", got, want)
	}

	// A linked picture in a wrapper keeps its link.
	got = email(`<p>Text.</p><a href="https://e.example/"><div><img src="https://e.example/p.jpg" width="600" alt="Photo"></div></a>`)
	if !strings.Contains(got, `<a href="https://e.example/" rel="nofollow noreferrer noopener" target="_blank"><img`) {
		t.Errorf("Email = %q, want the picture linked", got)
	}
}

func TestEmailEchoIcons(t *testing.T) {
	// An icon with no alt beside a text link to the same address goes.
	got := email(`<p><a href="https://e.example/like"><img src="https://e.example/heart.png" width="18" height="18" alt=""></a> <a href="https://e.example/like">Like</a></p>`)
	if strings.Contains(got, "heart.png") || !strings.Contains(got, ">Like</a>") {
		t.Errorf("Email = %q, want only the text link", got)
	}

	// Kept: an icon with alt text, and one beside a link elsewhere.
	for _, raw := range []string{
		`<p><a href="https://e.example/x"><img src="https://e.example/x.png" width="18" height="18" alt="X"></a> <a href="https://e.example/x">Follow</a></p>`,
		`<p><a href="https://e.example/a"><img src="https://e.example/a.png" width="18" height="18" alt=""></a> <a href="https://e.example/b">Other</a></p>`,
	} {
		if got := email(raw); !strings.Contains(got, "<img") {
			t.Errorf("Email(%q) = %q, want the icon kept", raw, got)
		}
	}
}

func TestEmailJoinsIcons(t *testing.T) {
	icon := func(name string) string {
		return `<a href="https://e.example/` + name + `"><img src="https://e.example/` + name + `.png" width="24" height="24" alt="` + name + `"></a>`
	}
	tests := []struct {
		name, raw, want string
	}{
		{
			"lone icon before a short line",
			`<table><tr><td>` + icon("avatar") + `</td></tr><tr><td>Ade Okafor</td></tr></table><p>Body text.</p>`,
			`<p>` + icon("avatar") + ` Ade Okafor</p><p>Body text.</p>`,
		},
		{
			"icons in a row become one line",
			`<table><tr><td>` + icon("x") + `</td></tr><tr><td>` + icon("web") + `</td></tr></table><p>Body text.</p>`,
			`<p>` + icon("x") + ` ` + icon("web") + `</p><p>Body text.</p>`,
		},
		{
			"several icons stay apart from the line after them",
			`<p>` + icon("x") + icon("web") + `</p><p>Short line.</p>`,
			`<p>` + icon("x") + icon("web") + `</p><p>Short line.</p>`,
		},
		{
			"a lone icon stays apart from a long paragraph",
			`<p>` + icon("x") + `</p><p>` + strings.Repeat("A long paragraph. ", 6) + `</p>`,
			`<p>` + icon("x") + `</p><p>` + strings.Repeat("A long paragraph. ", 6) + `</p>`,
		},
	}
	for _, tt := range tests {
		root, err := cleanTree(tt.raw, "")
		if err != nil {
			t.Fatal(err)
		}
		markIcons(root)
		joinIcons(root)
		var b strings.Builder
		for n := root.FirstChild; n != nil; n = n.NextSibling {
			html.Render(&b, n)
		}
		got := strings.ReplaceAll(b.String(), ` class="email-icon"`, "")
		if norm(got) != norm(tt.want) {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}
}

// norm returns s with "/>" as ">" and runs of whitespace as one space, so
// rendered HTML compares with HTML written by hand.
func norm(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "/>", ">")), " ")
}

func TestEmailQuietFooter(t *testing.T) {
	got := email(`<p><a href="https://e.example/web">View this email in your browser</a></p>` +
		`<p>The body of the email, long enough to read.</p>` +
		`<p><a href="https://e.example/share">Share this post</a></p>` +
		`<p><a href="https://e.example/unsub">Unsubscribe</a></p>` +
		`<p><a href="https://e.example/app"><img src="https://e.example/app.png" width="140" height="42" alt="Get the app"></a><a href="https://e.example/start">Start writing</a></p>` +
		`<p><a href="https://e.example/pb"><img src="https://e.example/pb.png" width="100" height="30" alt=""></a></p>`)
	body, foot, ok := strings.Cut(got, `<aside class="email-foot">`)
	if !ok {
		t.Fatalf("Email = %q, want a footer", got)
	}
	if body != "<p>The body of the email, long enough to read.</p>" {
		t.Errorf("body = %q, want only the paragraph", body)
	}
	for _, want := range []string{"View this email in your browser", "Share this post", "Unsubscribe", ">Get the app</a> <a", "Start writing"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer = %q, want %q in it", foot, want)
		}
	}
	if strings.Contains(foot, "<img") || strings.Contains(foot, "pb.png") || strings.Contains(foot, "e.example/pb") {
		t.Errorf("footer = %q, want its pictures as their alt text, or gone", foot)
	}

	// A line that offers more than the email elsewhere stays.
	got = email(`<p>By Ines • <a href="https://e.example/web">View in browser</a></p><p>Body text that is long enough.</p><p><a href="https://e.example/unsub">Unsubscribe</a></p>`)
	if !strings.HasPrefix(got, "<p>By Ines") {
		t.Errorf("Email = %q, want the byline kept in place", got)
	}
}

// The sender can't fake the classes and data attributes the policy lets
// through for this package's own markup.
func TestEmailDropsSenderMarkers(t *testing.T) {
	got := email(`<figure class="embed" data-embed="youtube" data-embed-id="abc"><img src="https://e.example/p.jpg" width="600" alt="P"></figure>` +
		`<p><img src="https://e.example/big.jpg" width="600" class="email-icon" alt="Big"></p>` +
		`<aside class="email-foot">Not a footer.</aside>` +
		`<p><img data-src="https://e.example/lazy.jpg" width="600" alt="Lazy"></p>`)
	for _, gone := range []string{"class=", "data-embed"} {
		if strings.Contains(got, gone) {
			t.Errorf("Email kept the sender's %q: %s", gone, got)
		}
	}
	if !strings.Contains(got, `src="https://e.example/lazy.jpg"`) {
		t.Errorf("Email lost a lazy image's source: %s", got)
	}
}

// A short paragraph with a number, right before the footer, stays in the
// article.
func TestEmailFooterNumber(t *testing.T) {
	root, err := cleanTree(`<p>Hello, this is the letter.</p><p>We planted 12000 trees.</p><p>© 2026 Example · <a href="https://e.example/unsubscribe">Unsubscribe</a></p>`, "")
	if err != nil {
		t.Fatal(err)
	}
	foot := footer(root)
	if len(foot) != 1 || !strings.Contains(textContent(foot[0]), "Unsubscribe") {
		t.Errorf("footer = %d blocks, want only the unsubscribe line", len(foot))
	}
}
