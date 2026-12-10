package web

import (
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// cssBlock returns the declarations of the rule that opens with selector in
// css, one per element, in order. The rule must hold no nested blocks.
func cssBlock(t *testing.T, css, selector string) []string {
	t.Helper()
	i := strings.Index(css, selector+" {")
	if i < 0 {
		t.Fatalf("no %s rule", selector)
	}
	body := css[i+len(selector)+2:]
	body = body[:strings.Index(body, "}")]
	var decls []string
	for d := range strings.SplitSeq(cssComment.ReplaceAllString(body, ""), ";") {
		if d = strings.TrimSpace(d); d != "" {
			decls = append(decls, d)
		}
	}
	return decls
}

// colorTokens returns the names of the custom properties in decls whose value
// is a color, sorted.
func colorTokens(decls []string) []string {
	var names []string
	for _, d := range decls {
		name, value, ok := strings.Cut(d, ":")
		value = strings.TrimSpace(value)
		if ok && strings.HasPrefix(name, "--") && (strings.HasPrefix(value, "#") || strings.HasPrefix(value, "rgb")) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// The dark theme's values are written twice in tokens.css, for the system
// setting and for the user's choice, so they must stay the same; every
// color token needs a dark value.
func TestDarkThemeTokens(t *testing.T) {
	b, err := os.ReadFile("shared/styles/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)

	system := cssBlock(t, css, `:root:not([data-theme="light"])`)
	chosen := cssBlock(t, css, `:root[data-theme="dark"]`)
	if !slices.Equal(system, chosen) {
		t.Errorf("the dark theme's two blocks differ:\nsystem: %q\nchosen: %q", system, chosen)
	}

	light := colorTokens(cssBlock(t, css, ":root"))
	dark := colorTokens(chosen)
	if len(light) == 0 {
		t.Fatal("found no color tokens on :root")
	}
	if !slices.Equal(light, dark) {
		t.Errorf("light and dark define different color tokens:\nlight: %q\ndark:  %q", light, dark)
	}
}

// tokenColors returns the hex color tokens in decls, by name.
func tokenColors(decls []string) map[string]string {
	colors := map[string]string{}
	for _, d := range decls {
		name, value, ok := strings.Cut(d, ":")
		if value = strings.TrimSpace(value); ok && strings.HasPrefix(value, "#") {
			colors[strings.TrimSpace(name)] = value
		}
	}
	return colors
}

// luminance is a #rgb or #rrggbb color's relative luminance, as WCAG
// defines it.
func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if len(h) != 6 || err != nil {
		t.Fatalf("%q isn't a #rgb or #rrggbb color", hex)
	}
	var l float64
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		c := float64(n>>(16-8*i)&0xff) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l += weight * c
	}
	return l
}

func contrast(t *testing.T, a, b string) float64 {
	la, lb := luminance(t, a), luminance(t, b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// Text passes WCAG AA (4.5:1) on every background it sits on, in both
// themes, and a form field's or outline button's edge passes WCAG's 3:1 for
// a control's boundary.
func TestTokenContrast(t *testing.T) {
	b, err := os.ReadFile("shared/styles/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	light := tokenColors(cssBlock(t, css, ":root"))
	dark := maps.Clone(light)
	maps.Copy(dark, tokenColors(cssBlock(t, css, `:root[data-theme="dark"]`)))

	// The column, the page around it and a read card's tint.
	backgrounds := []string{"--bg", "--bg-page", "--read-bg"}
	checks := []struct {
		fg, bg []string
		min    float64
	}{
		{[]string{"--text", "--text-2", "--text-3", "--accent", "--brand-strong", "--danger"}, backgrounds, 4.5},
		{[]string{"--border-strong"}, backgrounds, 3},
		{[]string{"--on-danger-bg"}, []string{"--danger-bg"}, 4.5},
		// Filled buttons: the primary's and Delete's text is the background.
		{[]string{"--bg"}, []string{"--text", "--danger"}, 4.5},
	}
	for theme, colors := range map[string]map[string]string{"light": light, "dark": dark} {
		for _, c := range checks {
			for _, fg := range c.fg {
				for _, bg := range c.bg {
					if colors[fg] == "" || colors[bg] == "" {
						t.Fatalf("%s: no hex value for %s or %s", theme, fg, bg)
					}
					if r := contrast(t, colors[fg], colors[bg]); r < c.min {
						t.Errorf("%s: %s on %s is %.2f:1, under %.1f:1; darken or lighten %s in tokens.css", theme, fg, bg, r, c.min, fg)
					}
				}
			}
		}
	}
}

// motionProperties are the properties a transition may not name outside
// prefers-reduced-motion: no-preference: they move, scale or resize things.
var motionProperties = map[string]bool{
	"transform": true, "translate": true, "scale": true, "rotate": true,
	"all": true, "block-size": true, "height": true, "clip-path": true,
}

// motionOutsideOptIn returns a description of each piece of motion in css
// that isn't inside a @media (prefers-reduced-motion: no-preference) block:
// animations, transitions of motionProperties and @view-transition rules.
// The spinner's pulse under prefers-reduced-motion: reduce is allowed.
func motionOutsideOptIn(css string) []string {
	css = cssComment.ReplaceAllString(css, "")
	var (
		stack []string // the preludes of the open blocks, outermost first
		found []string
		start int
	)
	optedIn := func() bool {
		return slices.ContainsFunc(stack, func(p string) bool {
			return strings.HasPrefix(p, "@media") && strings.Contains(p, "prefers-reduced-motion: no-preference")
		})
	}
	spinnerPulse := func() bool {
		return len(stack) > 0 && stack[len(stack)-1] == ".spinner" &&
			slices.ContainsFunc(stack, func(p string) bool {
				return strings.HasPrefix(p, "@media") && strings.Contains(p, "prefers-reduced-motion: reduce")
			})
	}
	where := func() string { return strings.Join(stack, " > ") }
	declaration := func(d string) {
		name, value, ok := strings.Cut(strings.TrimSpace(d), ":")
		if !ok || optedIn() {
			return
		}
		name = strings.TrimSpace(name)
		switch name {
		case "animation", "animation-name":
			if !spinnerPulse() {
				found = append(found, where()+": "+strings.TrimSpace(d))
			}
		case "transition", "transition-property":
			for w := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
				if motionProperties[w] {
					found = append(found, where()+": "+strings.TrimSpace(d))
					break
				}
			}
		}
	}
	for i, c := range css {
		switch c {
		case '{':
			prelude := strings.Join(strings.Fields(css[start:i]), " ")
			if strings.HasPrefix(prelude, "@view-transition") && !optedIn() {
				found = append(found, where()+": "+prelude)
			}
			stack = append(stack, prelude)
			start = i + 1
		case ';':
			declaration(css[start:i])
			start = i + 1
		case '}':
			declaration(css[start:i])
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			start = i + 1
		}
	}
	return found
}

// Motion is opt-in: every animation, and every transition that moves
// something, is written inside @media (prefers-reduced-motion: no-preference).
func TestMotionIsOptIn(t *testing.T) {
	for _, name := range stylesheets(t) {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if found := motionOutsideOptIn(string(b)); len(found) > 0 {
			t.Errorf("%s has motion outside @media (prefers-reduced-motion: no-preference):\n%s", name, strings.Join(found, "\n"))
		}
	}

	tests := []struct {
		name string
		css  string
		ok   bool
	}{
		{"animation at the top level", `.a { animation: x 1s; }`, false},
		{"animation-name at the top level", `.a { animation-name: x }`, false},
		{"animation inside no-preference", `@media (prefers-reduced-motion: no-preference) { .a { animation: x 1s; } }`, true},
		{"animation nested in a layer", `@layer components { @media (prefers-reduced-motion: no-preference) { .a { animation: x 1s; } } }`, true},
		{"animation in a layer only", `@layer components { .a { animation: x 1s; } }`, false},
		{"background-color transition", `.a { transition: background-color 150ms ease-out; }`, true},
		{"color and opacity transitions", `.a { transition: color 150ms, opacity 150ms; }`, true},
		{"transform transition", `.a { transition: transform 150ms; }`, false},
		{"transform as a later transition", `.a { transition: color 150ms, transform 150ms; }`, false},
		{"all transition", `.a { transition: all 150ms; }`, false},
		{"transition-property height", `.a { transition-property: height; }`, false},
		{"transform transition inside no-preference", `@media (prefers-reduced-motion: no-preference) { .a { transition: transform 150ms; } }`, true},
		{"view transition at the top level", `@view-transition { navigation: auto; }`, false},
		{"view transition inside no-preference", `@media (prefers-reduced-motion: no-preference) { @view-transition { navigation: auto; } }`, true},
		{"spinner pulse inside reduce", `@media (prefers-reduced-motion: reduce) { .spinner { animation: pulse 1.6s infinite; } }`, true},
		{"another animation inside reduce", `@media (prefers-reduced-motion: reduce) { .a { animation: pulse 1.6s infinite; } }`, false},
		{"commented-out animation", `.a { /* animation: x 1s; */ color: red; }`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := motionOutsideOptIn(tt.css)
			if ok := len(found) == 0; ok != tt.ok {
				t.Errorf("motionOutsideOptIn(%q) = %q, want ok = %v", tt.css, found, tt.ok)
			}
		})
	}
}

// stylesheets returns the paths of the source stylesheets: every .css file
// under shared, app and admin.
func stylesheets(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, dir := range []string{"shared", "app", "admin"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && filepath.Ext(path) == ".css" {
				names = append(names, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(names) == 0 {
		t.Fatal("found no stylesheets under shared, app or admin")
	}
	return names
}

// The web fonts swap in when they arrive (font-display: swap), so each stack
// names its size-matched fallback face right after the web font, and the face
// sets the overrides that make it match (see shared/styles/fonts.css).
func TestFontStacksHaveFallbacks(t *testing.T) {
	tokens, err := os.ReadFile("shared/styles/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	fonts, err := os.ReadFile("shared/styles/fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	faces := fontFaces(string(fonts))

	for _, tt := range []struct{ token, font string }{
		{"--font-display", "Bricolage Grotesque"},
		{"--font-reading", "Newsreader"},
	} {
		t.Run(tt.token, func(t *testing.T) {
			fallback := tt.font + " Fallback"
			var stack []string
			for _, d := range cssBlock(t, string(tokens), ":root") {
				if name, value, ok := strings.Cut(d, ":"); ok && strings.TrimSpace(name) == tt.token {
					for f := range strings.SplitSeq(value, ",") {
						stack = append(stack, strings.Trim(strings.TrimSpace(f), `"`))
					}
				}
			}
			if len(stack) < 2 || stack[0] != tt.font || stack[1] != fallback {
				t.Errorf("%s = %q, want %q then %q first", tt.token, stack, tt.font, fallback)
			}

			face, ok := faces[fallback]
			if !ok {
				t.Fatalf("fonts.css has no @font-face for %q", fallback)
			}
			for _, want := range []string{"src", "size-adjust", "ascent-override", "descent-override", "line-gap-override"} {
				if face[want] == "" {
					t.Errorf("%q's @font-face doesn't set %s", fallback, want)
				}
			}
			if !strings.HasPrefix(face["src"], "local(") {
				t.Errorf("%q's src = %q, want local fonts", fallback, face["src"])
			}
		})
	}
}

// fontFaces returns the descriptors of each @font-face in css, by family name.
func fontFaces(css string) map[string]map[string]string {
	css = cssComment.ReplaceAllString(css, "")
	faces := map[string]map[string]string{}
	for _, rest := range strings.Split(css, "@font-face")[1:] {
		open, end := strings.Index(rest, "{"), strings.Index(rest, "}")
		if open < 0 || end < open {
			continue
		}
		descs := map[string]string{}
		for d := range strings.SplitSeq(rest[open+1:end], ";") {
			if name, value, ok := strings.Cut(d, ":"); ok {
				descs[strings.TrimSpace(name)] = strings.TrimSpace(value)
			}
		}
		faces[strings.Trim(descs["font-family"], `"`)] = descs
	}
	return faces
}
