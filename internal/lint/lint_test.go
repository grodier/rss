package lint

import (
	"bufio"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// root is the repository's root, from this package's directory.
const root = "../.."

// skipDirs are never walked: dependencies, builds and git's own files.
var skipDirs = map[string]bool{"node_modules": true, "dist": true, ".git": true, ".terraform": true}

// files returns the paths, relative to root and slash-separated, of the files
// under dirs (relative to root) for which keep returns true.
func files(t *testing.T, keep func(path string) bool, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if skipDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if keep(rel) {
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func isGo(p string) bool     { return strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") }
func isGoTest(p string) bool { return strings.HasSuffix(p, "_test.go") }

// goSource parses each non-test Go file under internal and cmd and calls fn
// with it.
func goSource(t *testing.T, fn func(path string, fset *token.FileSet, f *ast.File)) {
	t.Helper()
	for _, p := range files(t, isGo, "internal", "cmd", "tools", "migrations", "web") {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(root, p), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		fn(p, fset, f)
	}
}

// calls returns the positions in f of calls to pkg.name (pkg as imported) or,
// with pkg "", of method calls named name.
func calls(fset *token.FileSet, f *ast.File, pkg, name string) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != name {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); pkg == "" || (ok && id.Name == pkg) {
			out = append(out, fset.Position(c.Pos()).String())
		}
		return true
	})
	return out
}

// Missing records get the app's 404 page, not net/http's plain text.
func TestNoHTTPNotFound(t *testing.T) {
	goSource(t, func(p string, fset *token.FileSet, f *ast.File) {
		for _, pos := range append(calls(fset, f, "http", "NotFound"), calls(fset, f, "http", "NotFoundHandler")...) {
			t.Errorf("%s: use s.notFoundResponse(w, r), not http.NotFound", pos)
		}
	})
}

// Only the commands handle OS signals; long-running components take a
// context and stop when it's canceled.
func TestSignalsOnlyInCommands(t *testing.T) {
	goSource(t, func(p string, fset *token.FileSet, f *ast.File) {
		for _, imp := range f.Imports {
			if imp.Path.Value == `"os/signal"` && !strings.HasPrefix(p, "cmd/") {
				t.Errorf("%s imports os/signal: only cmd/www and cmd/admin handle signals; take a context.Context instead", p)
			}
		}
	})
}

// Logging goes through slog (s.logger), never the log package.
func TestNoStdLog(t *testing.T) {
	goSource(t, func(p string, fset *token.FileSet, f *ast.File) {
		for _, imp := range f.Imports {
			if imp.Path.Value == `"log"` {
				t.Errorf("%s imports log: log with slog (s.logger, s.logError)", p)
			}
		}
	})
}

// templateHTML are the only files allowed to convert a string to
// template.HTML, each for markup it builds itself. Article HTML is made safe
// by sanitize.HTML and by nothing else.
var templateHTML = map[string]string{
	"internal/sanitize/sanitize.go": "the sanitizer's output",
	"internal/admin/html.go":        "<wbr> breaks in escaped text",
	"internal/admin/chart/chart.go": "SVG built from numbers",
	"internal/assets/assets.go":     "link and script tags from Vite's manifest",
}

func TestTemplateHTMLConversions(t *testing.T) {
	goSource(t, func(p string, fset *token.FileSet, f *ast.File) {
		if _, ok := templateHTML[p]; ok {
			return
		}
		for _, pos := range calls(fset, f, "template", "HTML") {
			t.Errorf("%s: converts to template.HTML; render article HTML through sanitize.HTML, and let templates escape the rest", pos)
		}
	})
}

// JSON is only for the healthcheck and its error path; a future JSON API
// gets its own subrouter with JSON error handlers.
func TestJSONOnlyForHealthcheck(t *testing.T) {
	allowed := []string{"internal/server/healthcheck.go", "internal/server/errors.go", "internal/admin/healthcheck.go", "internal/admin/errors.go"}
	goSource(t, func(p string, fset *token.FileSet, f *ast.File) {
		if slices.Contains(allowed, p) {
			return
		}
		for _, pos := range calls(fset, f, "", "writeJSON") {
			t.Errorf("%s: writeJSON is only for /healthcheck; pages render HTML (s.renderHTML)", pos)
		}
	})
}

// Two parallel tests can read the same clock, so rows are named with
// psqltest.Unique().
func TestTestsNameRowsWithUnique(t *testing.T) {
	for _, p := range files(t, isGoTest, "internal", "cmd", "tools") {
		if strings.Contains(read(t, p), "Unix"+"Nano()") {
			t.Errorf("%s: name test rows with psqltest.Unique(), not the clock (two parallel tests can read the same nanosecond)", p)
		}
	}
}

// goDeps are go.mod's direct requirements and tools, each with why it's
// worth having over the standard library. A new one needs a line here.
var goDeps = map[string]string{
	"github.com/alexedwards/scs/postgresstore": "sessions stored in Postgres",
	"github.com/alexedwards/scs/v2":            "sessions",
	"github.com/go-chi/chi/v5":                 "routing with URL parameters and middleware groups",
	"github.com/go-playground/form/v4":         "decoding forms into structs",
	"github.com/lib/pq":                        "the Postgres driver",
	"codeberg.org/readeck/go-readability/v2":   "extracting a clipped page's article text",
	"github.com/microcosm-cc/bluemonday":       "sanitizing untrusted article HTML",
	"github.com/mmcdole/gofeed":                "parsing RSS, Atom and JSON Feed",
	"github.com/pressly/goose/v3":              "migrations",
	"golang.org/x/crypto":                      "Argon2id",
	"golang.org/x/net":                         "parsing HTML",
	"golang.org/x/text":                        "Unicode normalization",
	"honnef.co/go/tools/cmd/staticcheck":       "the linter CI runs (a tool, not a dependency)",
}

// forbiddenGoDeps are never added: Go tests use the standard library.
var forbiddenGoDeps = []string{"github.com/stretchr/testify", "github.com/onsi/gomega", "github.com/onsi/ginkgo", "gopkg.in/check.v1"}

func TestGoDependenciesJustified(t *testing.T) {
	direct := map[string]bool{}
	inRequire := false
	sc := bufio.NewScanner(strings.NewReader(read(t, "go.mod")))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		for _, bad := range forbiddenGoDeps {
			if strings.Contains(line, bad) {
				t.Errorf("go.mod requires %s: Go tests use the standard library only", bad)
			}
		}
		switch {
		case line == "require (":
			inRequire = true
		case line == ")":
			inRequire = false
		case strings.HasPrefix(line, "tool "):
			direct[strings.TrimPrefix(line, "tool ")] = true
		case strings.HasPrefix(line, "require ") && !strings.Contains(line, "// indirect"):
			direct[strings.Fields(line)[1]] = true
		case inRequire && line != "" && !strings.Contains(line, "// indirect"):
			direct[strings.Fields(line)[0]] = true
		}
	}
	for _, m := range slices.Sorted(maps.Keys(direct)) {
		if _, ok := goDeps[m]; !ok {
			t.Errorf("go.mod requires %s directly: prefer the standard library; if it's worth it, add it to goDeps with one line on why (and say why in the PR)", m)
		}
	}
	for _, m := range slices.Sorted(maps.Keys(goDeps)) {
		if !direct[m] {
			t.Errorf("goDeps lists %s, which go.mod no longer requires directly: delete it", m)
		}
	}
}

// npmDevDeps are the npm projects' devDependencies, each with why.
var npmDevDeps = map[string]map[string]string{
	"web/package.json": {
		"happy-dom":  "a DOM for Vitest",
		"prettier":   "formatting",
		"typescript": "type checking",
		"vite":       "the build",
		"vitest":     "tests",
	},
	"infra/email-worker/package.json": {
		"@cloudflare/workers-types": "the Workers runtime's types",
		"prettier":                  "formatting",
		"typescript":                "type checking",
		"vitest":                    "tests",
	},
}

// exactVersion is a pinned npm version, with no range.
var exactVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// The frontend has one runtime library, web-vitals, pinned to an exact
// version; every devDependency is justified.
func TestNPMDependenciesJustified(t *testing.T) {
	for _, p := range slices.Sorted(maps.Keys(npmDevDeps)) {
		var pkg struct {
			Dependencies    map[string]string
			DevDependencies map[string]string
		}
		if err := json.Unmarshal([]byte(read(t, p)), &pkg); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		want := npmDevDeps[p]
		for _, name := range slices.Sorted(maps.Keys(pkg.DevDependencies)) {
			if _, ok := want[name]; !ok {
				t.Errorf("%s: devDependency %s isn't in npmDevDeps: add it with one line on why", p, name)
			}
		}
		for name, version := range pkg.Dependencies {
			if p != "web/package.json" || name != "web-vitals" {
				t.Errorf("%s: runtime dependency %s: the frontend uses no runtime library but web-vitals", p, name)
			} else if !exactVersion.MatchString(version) {
				t.Errorf("%s: web-vitals is %q; pin an exact version", p, version)
			}
		}
	}
}

// pageTemplates returns the reader's and the admin's page templates (not
// partials or emails).
func pageTemplates(t *testing.T) []string {
	return files(t, func(p string) bool {
		return strings.HasSuffix(p, ".html") && !strings.Contains(p, "/partials/")
	}, "internal/ui/templates", "internal/ui/admin")
}

var (
	inlineStyle   = regexp.MustCompile(`\sstyle\s*=`)
	inlineHandler = regexp.MustCompile(`\son[a-z]+\s*=\s*["']`)
	scriptTag     = regexp.MustCompile(`<script\b[^>]*>`)
)

// The CSP blocks inline styles, scripts and handlers. Emails, which need
// inline styles, aren't pages.
func TestTemplatesHaveNoInlineStyleOrScript(t *testing.T) {
	all := files(t, func(p string) bool { return strings.HasSuffix(p, ".html") }, "internal/ui/templates", "internal/ui/admin")
	for _, p := range all {
		src := read(t, p)
		if inlineStyle.MatchString(src) {
			t.Errorf("%s: an inline style attribute; the CSP blocks it, so style with a class in web/", p)
		}
		if m := inlineHandler.FindString(src); m != "" {
			t.Errorf("%s: an inline handler (%s); the CSP blocks it, so hook a module in web/ onto a data-* attribute", p, strings.TrimSpace(m))
		}
		for _, tag := range scriptTag.FindAllString(src, -1) {
			if !strings.Contains(tag, "src=") {
				t.Errorf("%s: an inline <script>; the CSP blocks it, so add a module to the page group's entry", p)
			}
		}
	}
}

// Each page names its page group once, which links its styles and scripts.
func TestPagesNameOneAssetGroup(t *testing.T) {
	for _, p := range pageTemplates(t) {
		if n := strings.Count(read(t, p), `{{template "assets"`); n != 1 {
			t.Errorf(`%s names %d page groups; a page names one in its head: {{template "assets" "<group>"}}`, p, n)
		}
	}
}

// Logged-in pages carry the reader's theme and layout on <html>.
func TestLoggedInPagesCarryTheme(t *testing.T) {
	for _, p := range pageTemplates(t) {
		src := read(t, p)
		if strings.Contains(src, `{{template "app-nav"`) && !strings.Contains(src, `{{template "html-theme"`) {
			t.Errorf(`%s has the app nav but not {{template "html-theme" .Nav}} on <html>`, p)
		}
	}
}

// The reader's search boxes are the search-box partial, filled from a
// searchBox by the handler.
func TestSearchBoxesUsePartial(t *testing.T) {
	for _, p := range files(t, func(p string) bool { return strings.HasSuffix(p, ".html") }, "internal/ui/templates") {
		if p != "internal/ui/templates/partials/search_box.html" && strings.Contains(read(t, p), `type="search"`) {
			t.Errorf(`%s writes a search box by hand; use {{template "search-box"}} (partials/search_box.html) with a searchBox`, p)
		}
	}
}

var (
	radiusDecl  = regexp.MustCompile(`border(?:-[a-z]+)*-radius\s*:\s*([^;}]+)`)
	cssComments = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// literalRadii counts the literal radii already in each stylesheet, which
// predate this check. Don't add one: the count must match, so fixing one
// means lowering it here.
var literalRadii = map[string]int{
	"web/app/styles/partials/article.css":    3,
	"web/app/styles/partials/search.css":     5,
	"web/admin/styles/partials/chart.css":    1,
	"web/admin/styles/partials/page.css":     1,
	"web/admin/styles/partials/shell.css":    2,
	"web/admin/styles/partials/table.css":    2,
	"web/admin/styles/partials/waitlist.css": 1,
	"web/admin/styles/partials/webperf.css":  2,
	"web/shared/styles/base.css":             1,
}

// Corners use the radius tokens: --radius, --radius-sm or --radius-control.
// 0 and 50% (a circle) aren't corners to choose.
func TestRadiiUseTokens(t *testing.T) {
	got := map[string]int{}
	var where []string
	for _, p := range files(t, func(p string) bool { return strings.HasSuffix(p, ".css") }, "web/app", "web/admin", "web/shared") {
		for _, m := range radiusDecl.FindAllStringSubmatch(cssComments.ReplaceAllString(read(t, p), ""), -1) {
			v := strings.TrimSpace(m[1])
			if strings.Contains(v, "var(--radius") || v == "0" || v == "50%" || v == "inherit" {
				continue
			}
			got[p]++
			where = append(where, p+": "+strings.TrimSpace(m[0]))
		}
	}
	if !maps.Equal(got, literalRadii) {
		t.Errorf("literal radii per file = %v, want %v: use var(--radius), var(--radius-sm) or var(--radius-control) from web/shared/styles/tokens.css (and lower literalRadii when you remove one):\n%s", got, literalRadii, strings.Join(where, "\n"))
	}
}

var tsAny = regexp.MustCompile(`(:\s*any\b|<any>|\bas any\b|\bany\[\])`)

// TypeScript is strict: an API the DOM types lack gets a declaration in
// web/shared/types/dom.d.ts, never any.
func TestTypeScriptHasNoAny(t *testing.T) {
	for _, p := range files(t, func(p string) bool { return strings.HasSuffix(p, ".ts") }, "web/app", "web/admin", "web/shared", "infra/email-worker") {
		sc := bufio.NewScanner(strings.NewReader(read(t, p)))
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if code, _, _ := strings.Cut(line, "//"); tsAny.MatchString(code) {
				t.Errorf("%s:%d: any; declare the missing API in web/shared/types/dom.d.ts", p, n)
			}
		}
	}
}

// This is a public repository: no links to Claude sessions in it. (Commit
// messages are checked by CI.)
func TestNoSessionLinks(t *testing.T) {
	link := regexp.MustCompile(`claude\.ai/code/` + `session_[A-Za-z0-9]`)
	text := func(p string) bool {
		switch filepath.Ext(p) {
		case ".go", ".md", ".html", ".ts", ".css", ".yml", ".yaml", ".sql", ".tf", ".json", ".txt", ".tmpl":
			return true
		}
		return false
	}
	for _, p := range files(t, text, ".") {
		if link.MatchString(read(t, p)) {
			t.Errorf("%s links a Claude session; this repository is public", p)
		}
	}
}

// Every package says what it's for in its doc comment, which is where a
// reader (or go doc) finds the layout.
func TestPackagesHaveDocComments(t *testing.T) {
	documented := map[string]bool{}
	for _, p := range files(t, isGo, "internal", "cmd", "tools", "migrations", "web") {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, p), nil, parser.ParseComments|parser.PackageClauseOnly)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(p)
		documented[dir] = documented[dir] || f.Doc != nil
	}
	for _, dir := range slices.Sorted(maps.Keys(documented)) {
		if !documented[dir] {
			t.Errorf("%s has no package doc comment: say what it's for in a doc.go", dir)
		}
	}
}

var literalColor = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab|lab|lch|color-mix)\(`)

// Colors come from the custom properties in tokens.css, which gives each a
// Light and a Dark value; a literal color anywhere else misses the Dark
// theme. (color-mix over tokens is fine: it's written in tokens.css too.)
func TestColorsUseTokens(t *testing.T) {
	for _, p := range files(t, func(p string) bool { return strings.HasSuffix(p, ".css") }, "web/app", "web/admin", "web/shared") {
		if p == "web/shared/styles/tokens.css" {
			continue
		}
		css := cssComments.ReplaceAllString(read(t, p), "")
		for _, m := range literalColor.FindAllString(css, -1) {
			if m == "color-mix(" {
				continue
			}
			t.Errorf("%s: literal color %s; use a color token from web/shared/styles/tokens.css (a new one needs a dark value)", p, m)
		}
	}
}
