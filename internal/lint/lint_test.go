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

func isGo(p string) bool { return strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") }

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

func TestGoDependenciesJustified(t *testing.T) {
	direct := map[string]bool{}
	inRequire := false
	sc := bufio.NewScanner(strings.NewReader(read(t, "go.mod")))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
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
		"oxlint":     "linting TypeScript (no any); typescript-eslint doesn't support TypeScript 7",
		"prettier":   "formatting",
		"stylelint":  "linting CSS (color and radius tokens)",
		"typescript": "type checking",
		"vite":       "the build",
		"vitest":     "tests",
	},
	"infra/email-worker/package.json": {
		"@cloudflare/workers-types": "the Workers runtime's types",
		"oxlint":                    "linting TypeScript (no any), as in web/",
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

// Logged-in pages start with Skip to content (in the app nav), which goes to
// their <main>.
func TestLoggedInPagesHaveSkipTarget(t *testing.T) {
	for _, p := range files(t, func(p string) bool {
		return strings.HasSuffix(p, ".html") && !strings.Contains(p, "/partials/")
	}, "internal/ui/templates") {
		src := read(t, p)
		if strings.Contains(src, `{{template "app-nav"`) && !mainTarget.MatchString(src) {
			t.Errorf(`%s has the app nav, whose Skip to content goes to #main, but no <main ... id="main" tabindex="-1">`, p)
		}
	}
}

var mainTarget = regexp.MustCompile(`<main\b[^>]*\sid="main" tabindex="-1"`)

// The reader's flashes are the flash partial, which makes them a status and
// has flash.ts focus them so they're read out.
func TestFlashesUsePartial(t *testing.T) {
	for _, p := range files(t, func(p string) bool { return strings.HasSuffix(p, ".html") }, "internal/ui/templates") {
		if p != "internal/ui/templates/partials/flash.html" && strings.Contains(read(t, p), `class="flash`) {
			t.Errorf(`%s writes a flash by hand; use {{template "flash" .Flash}} (partials/flash.html)`, p)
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

var (
	issueOrDocRef = regexp.MustCompile(`#[1-9]\d{1,3}\b|\b(?:decisions|features|architecture|backlog|conventions)\.md\b`)
	lineComment   = regexp.MustCompile(`(?m)^\s*//.*$`)
	blockComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// Comments say why, not when: an issue number is history git blame already
// has, and a pointer to a doc section breaks when the doc changes, so either
// makes PRs edit comments that weren't wrong.
func TestCommentsHaveNoIssueOrDocRefs(t *testing.T) {
	keep := func(p string) bool {
		switch {
		case strings.Contains(p, "/testdata/"), strings.HasPrefix(p, "migrations/"), strings.HasPrefix(p, "internal/lint/"):
			return false
		}
		return strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".css") || strings.HasSuffix(p, ".html")
	}
	for _, p := range files(t, keep, "cmd", "internal", "tools", "web", "infra/email-worker") {
		src := read(t, p)
		comments := blockComment.FindAllString(src, -1)
		if strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".ts") {
			comments = append(comments, lineComment.FindAllString(src, -1)...)
		}
		for _, c := range comments {
			if m := issueOrDocRef.FindString(c); m != "" {
				t.Errorf("%s: a comment cites %s; say why in the comment itself (git blame has the history)", p, m)
			}
		}
	}
}

var (
	loginNoun = regexp.MustCompile(`\bLogin\b`)
	appName   = regexp.MustCompile(`\bPaper[\s-]*[Rr]ound\b|\bpaper\s+[Rr]ound\b`)
)

// userText returns the text readers or admins may see in each file: the
// templates and emails, the frontend's modules and Go's string literals.
// Templates and modules are read whole; in Go only string literals are.
func userText(t *testing.T) map[string][]string {
	t.Helper()
	text := map[string][]string{}
	for _, p := range files(t, func(p string) bool {
		return strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".tmpl") || strings.HasSuffix(p, ".webmanifest")
	}, "internal/ui") {
		text[p] = []string{read(t, p)}
	}
	for _, p := range files(t, func(p string) bool {
		return strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".test.ts")
	}, "web/app", "web/shared", "web/admin") {
		text[p] = []string{read(t, p)}
	}
	goSource(t, func(p string, _ *token.FileSet, f *ast.File) {
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				text[p] = append(text[p], lit.Value)
			}
			return true
		})
	})
	return text
}

// "Log in" is a verb and buttons name actions, so the noun "Login" never
// appears; and the app's name is two capitalised words. Lower-case
// identifiers (/login, paperround.app, paper-round-subscriptions.opml) are
// fine.
func TestUIWording(t *testing.T) {
	text := userText(t)
	for _, p := range slices.Sorted(maps.Keys(text)) {
		for _, s := range text[p] {
			if loginNoun.MatchString(s) {
				t.Errorf(`%s: "Login"; write the verb, "Log in" (or "Log out")`, p)
			}
			for _, m := range appName.FindAllString(s, -1) {
				if m != "Paper Round" {
					t.Errorf(`%s: %q; the app is "Paper Round", two capitalised words`, p, m)
				}
			}
		}
	}
}
