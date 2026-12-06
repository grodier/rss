package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/ui"
	"github.com/grodier/rss/internal/validator"
)

var labelForRe = regexp.MustCompile(`<label[^>]*\sfor="([^"]+)"`)

func TestTemplateLabelsMatchInputs(t *testing.T) {
	files, err := fs.Glob(ui.Templates, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := fs.ReadFile(ui.Templates, f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, m := range labelForRe.FindAllStringSubmatch(src, -1) {
			if !strings.Contains(src, `id="`+m[1]+`"`) {
				t.Errorf("%s: label for=%q has no element with that id", f, m[1])
			}
		}
	}
}

func TestPasswordNotEchoed(t *testing.T) {
	const sentinel = "sentinel-pw-123"
	tests := []struct {
		name     string
		template string
		data     any
	}{
		{
			name:     "login",
			template: "login.html",
			data:     loginPage{Form: loginForm{Email: "a@b.co", Password: sentinel}},
		},
		{
			name:     "signup",
			template: "signup.html",
			data: signupPage{
				Form: signupForm{Name: "Ann", Email: "a@b.co", Password: sentinel},
			},
		},
		{
			name:     "reset password",
			template: "reset_password.html",
			data:     resetPasswordPage{Email: "a@b.co", Form: resetPasswordForm{Password: sentinel}},
		},
		{
			name:     "settings email",
			template: "settings_email.html",
			data:     settingsEmailPage{Form: emailForm{Email: "a@b.co", Password: sentinel}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(t)
			rr := httptest.NewRecorder()
			if err := s.renderHTML(rr, http.StatusUnprocessableEntity, tt.template, tt.data); err != nil {
				t.Fatal(err)
			}
			body := rr.Body.String()
			if strings.Contains(body, sentinel) {
				t.Error("response body contains the submitted password")
			}
			if !strings.Contains(body, "a@b.co") {
				t.Error("response body no longer echoes the email")
			}
		})
	}
}

// TestNoSignupLinks checks that no logged-out page links to /signup: while
// signup needs an invite, the page is only reached through an invite link.
func TestNoSignupLinks(t *testing.T) {
	s := newTestServer(t)
	h := s.router()

	do := func(method, target string) *httptest.ResponseRecorder {
		var body io.Reader
		if method == http.MethodPost {
			body = strings.NewReader("")
		}
		req := httptest.NewRequestWithContext(t.Context(), method, target, body)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	home := do(http.MethodGet, "/")
	login := do(http.MethodGet, "/login")
	failed := do(http.MethodPost, "/login")
	if failed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /login = %d, want 422", failed.Code)
	}
	for name, rr := range map[string]*httptest.ResponseRecorder{"GET /": home, "GET /login": login, "failed login": failed} {
		if strings.Contains(rr.Body.String(), `href="/signup"`) {
			t.Errorf("%s links to /signup", name)
		}
	}
	if !strings.Contains(home.Body.String(), `href="/login"`) {
		t.Error("GET / has no link to /login")
	}
}

// TestAppNav checks the nav partial: there are links to /, /saved, /feeds
// and /discover in that order, the link to /feeds says My feeds, the
// account link goes to /settings with the user's monogram, there's no logout
// form, and only the current section's link is marked aria-current.
func TestAppNav(t *testing.T) {
	ts, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	user := rss.User{ID: "00000000-0000-4000-8000-000000000001", Name: "ada lovelace"}
	tests := []struct {
		section string
		current string // href of the link marked current; "" for none
	}{
		{"home", "/"},
		{"saved", "/saved"},
		{"feeds", "/feeds"},
		{"discover", "/discover"},
		{"settings", "/settings"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run("section "+tt.section, func(t *testing.T) {
			var buf bytes.Buffer
			if err := ts["timeline.html"].ExecuteTemplate(&buf, "app-nav", navData{Section: tt.section, User: user}); err != nil {
				t.Fatal(err)
			}
			doc, err := html.Parse(&buf)
			if err != nil {
				t.Fatal(err)
			}
			links := findAll(doc, func(n *html.Node) bool { return n.Data == "a" && n.Parent != nil && n.Parent.Data == "li" })
			if len(links) != 4 {
				t.Fatalf("found %d nav links, want 4", len(links))
			}
			var hrefs []string
			for _, a := range links {
				hrefs = append(hrefs, attr(a, "href"))
			}
			if want := []string{"/", "/saved", "/feeds", "/discover"}; !slices.Equal(hrefs, want) {
				t.Errorf("nav links = %q, want %q", hrefs, want)
			}
			// Discover is the search place: its icon is the magnifier.
			var icon, link bytes.Buffer
			if err := ts["timeline.html"].ExecuteTemplate(&icon, "icon-search", nil); err != nil {
				t.Fatal(err)
			}
			if err := html.Render(&link, links[3]); err != nil {
				t.Fatal(err)
			}
			wantIcon, err := html.Parse(&icon)
			if err != nil {
				t.Fatal(err)
			}
			var iconHTML bytes.Buffer
			for _, svg := range findAll(wantIcon, func(n *html.Node) bool { return n.Data == "svg" }) {
				html.Render(&iconHTML, svg)
			}
			if !strings.Contains(link.String(), iconHTML.String()) {
				t.Errorf("Discover's link doesn't use the search icon: %s", link.String())
			}
			accounts := findAll(doc, func(n *html.Node) bool { return n.Data == "a" && hasClass(n, "rail-account") })
			if len(accounts) != 1 {
				t.Fatalf("found %d account links, want 1", len(accounts))
			}
			account := accounts[0]
			if got := attr(account, "href"); got != "/settings" {
				t.Errorf("account link href = %q, want /settings", got)
			}
			if got := strings.TrimSpace(textContent(account)); !strings.HasSuffix(got, "Settings") {
				t.Errorf("account link text = %q, want it to end with Settings", got)
			}
			avatars := findAll(account, func(n *html.Node) bool { return hasClass(n, "avatar") })
			if len(avatars) != 1 || textContent(avatars[0]) != "A" {
				t.Errorf("account link has no avatar with the monogram A")
			} else if !hasClass(avatars[0], "avatar-person") {
				t.Errorf("the account avatar isn't an avatar-person")
			}
			if forms := findAll(doc, func(n *html.Node) bool { return n.Data == "form" }); len(forms) != 0 {
				t.Errorf("found %d forms in the nav, want none", len(forms))
			}

			var current []string
			for _, a := range append(links, account) {
				href := attr(a, "href")
				if want, ok := map[string]string{"/feeds": "My feeds", "/saved": "Saved"}[href]; ok {
					if got := strings.TrimSpace(textContent(a)); got != want {
						t.Errorf("the nav link to %s says %q, want %s", href, got, want)
					}
				}
				if attr(a, "aria-current") == "page" {
					current = append(current, href)
				}
			}
			var want []string
			if tt.current != "" {
				want = []string{tt.current}
			}
			if !slices.Equal(current, want) {
				t.Errorf("links marked current = %q, want %q", current, want)
			}
		})
	}
}

// TestFlashPartial checks the flash partial: a status, marked for flash.ts,
// with the message as escaped text, and nothing at all without one.
func TestFlashPartial(t *testing.T) {
	ts, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		flash string
		want  string
	}{
		{"Subscription updated.", `<div class="flash" role="status" data-flash>Subscription updated.</div>`},
		{"Following <b>One</b>.", `<div class="flash" role="status" data-flash>Following &lt;b&gt;One&lt;/b&gt;.</div>`},
		{"", ""},
	}
	for _, tt := range tests {
		var buf bytes.Buffer
		if err := ts["timeline.html"].ExecuteTemplate(&buf, "flash", tt.flash); err != nil {
			t.Fatal(err)
		}
		if buf.String() != tt.want {
			t.Errorf("flash %q renders %q, want %q", tt.flash, buf.String(), tt.want)
		}
	}
}

// TestSkipLink checks a logged-in page (My feeds, with a flash): the first
// thing Tab reaches is Skip to content, which goes to the page's one <main>,
// focusable by script only so it takes focus from the link, and the flash
// is inside it.
func TestSkipLink(t *testing.T) {
	s := newTestServerWith(t, Services{SubscriptionService: listing()})
	req := httptest.NewRequest(http.MethodGet, "/feeds", nil)
	req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.sessionManager.Put(r.Context(), "flash", "Unfollowed One.")
		s.feedsHandler(w, r)
	})).ServeHTTP(rr, req)
	doc, err := html.Parse(rr.Body)
	if err != nil {
		t.Fatal(err)
	}

	focusable := findAll(doc, func(n *html.Node) bool {
		switch n.Data {
		case "a":
			return hasAttr(n, "href")
		case "button", "input", "select", "textarea":
			return attr(n, "type") != "hidden"
		}
		return hasAttr(n, "tabindex") && attr(n, "tabindex") != "-1"
	})
	if len(focusable) == 0 {
		t.Fatal("nothing on the page takes focus")
	}
	if first := focusable[0]; !hasClass(first, "skip-link") || attr(first, "href") != "#main" || textContent(first) != "Skip to content" {
		t.Errorf("the first focusable element is <%s class=%q href=%q>, want Skip to content linking to #main", first.Data, attr(first, "class"), attr(first, "href"))
	}

	mains := findAll(doc, func(n *html.Node) bool { return n.Data == "main" })
	if len(mains) != 1 {
		t.Fatalf("found %d <main>s, want 1", len(mains))
	}
	if target := byID(doc, "main"); target != mains[0] {
		t.Errorf(`id="main" isn't the page's <main>`)
	}
	if got := attr(mains[0], "tabindex"); got != "-1" {
		t.Errorf(`<main tabindex=%q>, want "-1"`, got)
	}
	flashes := findAll(mains[0], func(n *html.Node) bool { return hasClass(n, "flash") })
	if len(flashes) != 1 || attr(flashes[0], "role") != "status" || textContent(flashes[0]) != "Unfollowed One." {
		t.Errorf("want one status flash saying %q in <main>", "Unfollowed One.")
	}
}

func textContent(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func TestAvatarTone(t *testing.T) {
	seen := map[int]bool{}
	for i := range 100 {
		id := fmt.Sprintf("%08d-0000-4000-8000-000000000000", i)
		tone := avatarTone(id)
		if tone < 1 || tone > avatarTones {
			t.Fatalf("avatarTone(%q) = %d, want 1 to %d", id, tone, avatarTones)
		}
		if avatarTone(id) != tone {
			t.Fatalf("avatarTone(%q) is not stable", id)
		}
		seen[tone] = true
	}
	if len(seen) != avatarTones {
		t.Errorf("100 IDs got %d of the %d tones", len(seen), avatarTones)
	}
}

func TestMonogram(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"title", "kernel notes", "K"},
		{"leading punctuation", "“The Slow Web”", "T"},
		{"digit", "99% Invisible", "9"},
		{"non-Latin letter", "ëlan", "Ë"},
		{"https URL", "https://example.com/feed.xml", "E"},
		{"http URL with www", "http://www.blog.example/rss", "B"},
		{"empty", "", ""},
		{"no letters", "—", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := monogram(tt.in); got != tt.want {
				t.Errorf("monogram(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// renderForm renders a form page with s.renderHTML and parses it.
func renderForm(t *testing.T, template string, data any) *html.Node {
	t.Helper()
	s := newTestServer(t)
	rr := httptest.NewRecorder()
	if err := s.renderHTML(rr, http.StatusUnprocessableEntity, template, data); err != nil {
		t.Fatal(err)
	}
	doc, err := html.Parse(rr.Body)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func withFieldErrors(fields ...string) validator.Validator {
	var v validator.Validator
	for _, f := range fields {
		v.AddFieldError(f, f+" is wrong")
	}
	return v
}

// formInputs returns the inputs a user fills in: not hidden or read-only ones.
func formInputs(doc *html.Node) []*html.Node {
	return findAll(doc, func(n *html.Node) bool {
		return n.Data == "input" && attr(n, "type") != "hidden" && !hasAttr(n, "readonly")
	})
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func byID(doc *html.Node, id string) *html.Node {
	found := findAll(doc, func(n *html.Node) bool { return attr(n, "id") == id })
	if len(found) == 0 {
		return nil
	}
	return found[0]
}

func TestFormFieldErrorsDescribed(t *testing.T) {
	tests := []struct {
		name     string
		template string
		data     func(errFields ...string) any
		fields   []string
	}{
		{
			name:     "login",
			template: "login.html",
			data: func(errFields ...string) any {
				return loginPage{Form: loginForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"email", "password"},
		},
		{
			name:     "signup",
			template: "signup.html",
			data: func(errFields ...string) any {
				return signupPage{Form: signupForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"name", "email", "password"},
		},

		{
			name:     "forgot password",
			template: "forgot_password.html",
			data: func(errFields ...string) any {
				return forgotPasswordPage{Form: forgotPasswordForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"email"},
		},
		{
			name:     "reset password",
			template: "reset_password.html",
			data: func(errFields ...string) any {
				return resetPasswordPage{Form: resetPasswordForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"password"},
		},
		{
			name:     "settings name",
			template: "settings_name.html",
			data: func(errFields ...string) any {
				return settingsNamePage{Form: nameForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"name"},
		},
		{
			name:     "settings password",
			template: "settings_password.html",
			data: func(errFields ...string) any {
				return settingsPasswordPage{Form: passwordForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"current_password", "new_password"},
		},
		{
			name:     "settings email",
			template: "settings_email.html",
			data: func(errFields ...string) any {
				return settingsEmailPage{Form: emailForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"email", "password"},
		},
		{
			name:     "settings delete",
			template: "settings_delete.html",
			data: func(errFields ...string) any {
				return settingsDeletePage{Form: deleteAccountForm{Validator: withFieldErrors(errFields...)}}
			},
			fields: []string{"password"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name+" with errors", func(t *testing.T) {
			doc := renderForm(t, tt.template, tt.data(tt.fields...))
			inputs := formInputs(doc)
			if len(inputs) != len(tt.fields) {
				t.Fatalf("found %d inputs, want %d", len(inputs), len(tt.fields))
			}
			for _, in := range inputs {
				id := attr(in, "id")
				if got := attr(in, "aria-invalid"); got != "true" {
					t.Errorf("#%s: aria-invalid = %q, want true", id, got)
				}
				ids := strings.Fields(attr(in, "aria-describedby"))
				if !slices.Contains(ids, id+"-error") {
					t.Errorf("#%s: aria-describedby = %q, want it to name %s-error", id, attr(in, "aria-describedby"), id)
				}
				for _, ref := range ids {
					if byID(doc, ref) == nil {
						t.Errorf("#%s: aria-describedby names #%s, which isn't in the page", id, ref)
					}
				}
				if el := byID(doc, id+"-error"); el != nil {
					if want := id + " is wrong"; strings.TrimSpace(textContent(el)) != want {
						t.Errorf("#%s-error says %q, want %q", id, textContent(el), want)
					}
				}
			}
		})
		t.Run(tt.name+" without errors", func(t *testing.T) {
			doc := renderForm(t, tt.template, tt.data())
			for _, in := range formInputs(doc) {
				id := attr(in, "id")
				if hasAttr(in, "aria-invalid") {
					t.Errorf("#%s has aria-invalid without an error", id)
				}
				for _, ref := range strings.Fields(attr(in, "aria-describedby")) {
					if byID(doc, ref) == nil {
						t.Errorf("#%s: aria-describedby names #%s, which isn't in the page", id, ref)
					}
				}
			}
		})
	}
}

func TestFormAutofocus(t *testing.T) {
	autofocused := func(doc *html.Node) []string {
		var ids []string
		for _, n := range findAll(doc, func(n *html.Node) bool { return hasAttr(n, "autofocus") }) {
			ids = append(ids, attr(n, "id"))
		}
		return ids
	}

	t.Run("signup errors on email and password", func(t *testing.T) {
		doc := renderForm(t, "signup.html", signupPage{
			Form: signupForm{Validator: withFieldErrors("password", "email")},
		})
		if got := autofocused(doc); !slices.Equal(got, []string{"email"}) {
			t.Errorf("autofocus on %q, want [email]", got)
		}
	})
	t.Run("signup without errors", func(t *testing.T) {
		doc := renderForm(t, "signup.html", signupPage{Form: signupForm{}})
		if got := autofocused(doc); len(got) != 0 {
			t.Errorf("autofocus on %q, want none", got)
		}
	})
	t.Run("login without errors", func(t *testing.T) {
		doc := renderForm(t, "login.html", loginPage{})
		if got := autofocused(doc); len(got) != 0 {
			t.Errorf("autofocus on %q, want none", got)
		}
	})
	t.Run("login with only a non-field error", func(t *testing.T) {
		var v validator.Validator
		v.AddNonFieldError("Too many attempts. Try again in 1 minute.")
		doc := renderForm(t, "login.html", loginPage{Form: loginForm{Validator: v}})
		if got := autofocused(doc); len(got) != 0 {
			t.Errorf("autofocus on %q, want none", got)
		}
		alerts := findAll(doc, func(n *html.Node) bool { return n.Data == "div" && hasClass(n, "error") })
		if len(alerts) != 1 {
			t.Fatalf("found %d error divs, want 1", len(alerts))
		}
		if got := attr(alerts[0], "role"); got != "alert" {
			t.Errorf("error div role = %q, want alert", got)
		}
	})
}

func TestSignupHints(t *testing.T) {
	tests := []struct {
		field string
		hint  string
	}{
		{"name", "What should we call you? We'll use it in emails."},
		{"password", "At least 8 characters."},
	}
	for _, withErrors := range []bool{false, true} {
		var v validator.Validator
		if withErrors {
			v = withFieldErrors("name", "password")
		}
		doc := renderForm(t, "signup.html", signupPage{Form: signupForm{Validator: v}})
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s errors=%t", tt.field, withErrors), func(t *testing.T) {
				hint := byID(doc, tt.field+"-hint")
				if hint == nil {
					t.Fatalf("no #%s-hint", tt.field)
				}
				if got := strings.TrimSpace(textContent(hint)); got != tt.hint {
					t.Errorf("#%s-hint says %q, want %q", tt.field, got, tt.hint)
				}
				input := byID(doc, tt.field)
				if input == nil {
					t.Fatalf("no #%s", tt.field)
				}
				ids := strings.Fields(attr(input, "aria-describedby"))
				if !slices.Contains(ids, tt.field+"-hint") {
					t.Errorf("#%s: aria-describedby = %q, want it to name %s-hint", tt.field, attr(input, "aria-describedby"), tt.field)
				}
			})
		}
	}
}

func TestAvatarPartial(t *testing.T) {
	ts, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	const siteID = "22222222-2222-4222-8222-222222222222"
	tests := []struct {
		name string
		view avatarView
		want string
	}{
		{
			"icon",
			avatar(siteID, "Example", "/sites/"+siteID+"/icon?v=abc"),
			`<span class="avatar avatar-icon" aria-hidden="true"><img src="/sites/` + siteID + `/icon?v=abc" alt="" width="40" height="40" loading="lazy"></span>`,
		},
		{
			"letter",
			avatar(siteID, "https://www.example.com/feed", ""),
			fmt.Sprintf(`<span class="avatar tone-%d" aria-hidden="true">E</span>`, avatarTone(siteID)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := ts["timeline.html"].ExecuteTemplate(&buf, "avatar", tt.view); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("avatar =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestSince(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	tests := []struct {
		ago      time.Duration
		want     string
		relative bool
	}{
		{-time.Hour, "today", true}, // a future time
		{0, "today", true},
		{23 * time.Hour, "today", true},
		{day, "yesterday", true},
		{2 * day, "2 days ago", true},
		{13 * day, "13 days ago", true},
		{14 * day, "2 weeks ago", true},
		{59*day + 23*time.Hour, "8 weeks ago", true},
		{60 * day, "Sep 2026", false},
		{400 * day, "Oct 2025", false},
		// Its month in UTC: 23:30 on 31 Aug in New York is September.
		{now.Sub(time.Date(2025, 8, 31, 23, 30, 0, 0, time.FixedZone("EDT", -4*60*60))), "Sep 2025", false},
	}
	for _, tt := range tests {
		v := newSinceView(now.Add(-tt.ago), now)
		if v.Text != tt.want || v.Relative != tt.relative {
			t.Errorf("%v ago: sinceView = %+v, want {Text:%s Relative:%v}", tt.ago, v, tt.want, tt.relative)
		}
	}
}

func TestSinceDatePartial(t *testing.T) {
	ts, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-50 * time.Hour)
	old := time.Date(2025, 9, 14, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		t    time.Time
		want string
	}{
		{"relative", recent, `<time data-local="since" datetime="` + recent.UTC().Format(time.RFC3339) + `" title="` + recent.UTC().Format("2 Jan 2006 15:04 UTC") + `">2 days ago</time>`},
		{"month and year", old, `<time data-local="month" datetime="2025-09-14T08:00:00Z" title="14 Sep 2025">Sep 2025</time>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := ts["timeline.html"].ExecuteTemplate(&buf, "since-date", tt.t); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("since-date =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestPageTitlesNameTheApp(t *testing.T) {
	files, err := fs.Glob(ui.Templates, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	titleRe := regexp.MustCompile(`<title>([^<]*)</title>`)
	for _, f := range files {
		b, err := fs.ReadFile(ui.Templates, f)
		if err != nil {
			t.Fatal(err)
		}
		m := titleRe.FindSubmatch(b)
		if m == nil {
			continue
		}
		if !strings.HasPrefix(string(m[1]), "Paper Round") {
			t.Errorf("%s: <title> = %q, want it to start with Paper Round", f, m[1])
		}
	}
}

func TestSoloPagesShowBrand(t *testing.T) {
	expired := newTestServerWith(t, Services{TokenService: &fakeTokenStore{
		getFn: func(context.Context, []byte, string) (rss.Token, error) { return rss.Token{}, rss.ErrNoRecord },
	}})

	tests := []struct {
		name   string
		s      *Server
		method string
		target string
		status int
	}{
		{"404", newTestServer(t), http.MethodGet, "/does-not-exist", http.StatusNotFound},
		{"405", newTestServer(t), http.MethodGet, "/logout", http.StatusMethodNotAllowed},
		{"expired link", expired, http.MethodGet, "/confirm-email?token=used-token", http.StatusGone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			tt.s.router().ServeHTTP(rr, httptest.NewRequest(tt.method, tt.target, nil))
			if rr.Code != tt.status {
				t.Fatalf("status = %d, want %d", rr.Code, tt.status)
			}
			assertBodyContains(t, rr.Body.String(), `class="brand"`, `href="/"`)
		})
	}
}

// TestSunriseLogo checks which pages draw the logo inline, so its sun rises
// (partials/logo.html): the landing page and Log in do, with no <img> of
// logo.svg; the rail on logged-in pages keeps the still <img>.
func TestSunriseLogo(t *testing.T) {
	isInlineMark := func(n *html.Node) bool { return n.Data == "svg" && hasClass(n, "logo-mark") }
	isLogoImg := func(n *html.Node) bool { return n.Data == "img" && strings.Contains(attr(n, "src"), "logo") }

	for _, target := range []string{"/", "/login"} {
		t.Run(target, func(t *testing.T) {
			rr := httptest.NewRecorder()
			newTestServer(t).router().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			doc, err := html.Parse(rr.Body)
			if err != nil {
				t.Fatal(err)
			}
			marks := findAll(doc, isInlineMark)
			if len(marks) != 1 {
				t.Fatalf("found %d inline logos, want 1", len(marks))
			}
			if got := attr(marks[0], "aria-hidden"); got != "true" {
				t.Errorf("inline logo aria-hidden = %q, want true", got)
			}
			if imgs := findAll(doc, isLogoImg); len(imgs) != 0 {
				t.Errorf("found %d <img> of the logo, want 0", len(imgs))
			}
		})
	}

	t.Run("rail", func(t *testing.T) {
		ts, err := parseTemplates()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := ts["timeline.html"].ExecuteTemplate(&buf, "app-nav", navData{Section: "home", User: rss.User{ID: "00000000-0000-4000-8000-000000000001", Name: "ada lovelace"}}); err != nil {
			t.Fatal(err)
		}
		doc, err := html.Parse(&buf)
		if err != nil {
			t.Fatal(err)
		}
		if marks := findAll(doc, isInlineMark); len(marks) != 0 {
			t.Errorf("found %d inline logos in the rail, want 0", len(marks))
		}
		if imgs := findAll(doc, isLogoImg); len(imgs) != 1 {
			t.Errorf("found %d <img> of the logo in the rail, want 1", len(imgs))
		}
	})
}
func TestSiteName(t *testing.T) {
	tests := []struct {
		site rss.Site
		want string
	}{
		{rss.Site{Host: "medium.com/@alice", Title: "Alice"}, "Alice · Medium"},
		{rss.Site{Host: "mastodon.social/@bob", Title: "Bob"}, "Bob · mastodon.social"},
		// An untitled site's key already names its platform.
		{rss.Site{Host: "medium.com/@alice"}, "medium.com/@alice"},
		{rss.Site{Host: "example.com", Title: "Example"}, "Example"},
		{rss.Site{Host: "example.com"}, "example.com"},
	}
	for _, tt := range tests {
		if got := siteName(tt.site); got != tt.want {
			t.Errorf("siteName(%+v) = %q, want %q", tt.site, got, tt.want)
		}
	}
}
