package enrich

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtract(t *testing.T) {
	page, err := url.Parse("https://blog.example.com/2026/raised-beds/")
	if err != nil {
		t.Fatal(err)
	}
	read := func(t *testing.T, name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("a blog post gives its body", func(t *testing.T) {
		content, ok := Extract(page, read(t, "blog-post.html"))
		if !ok {
			t.Fatal("ok = false; want the post's body")
		}
		for _, want := range []string{
			"For six seasons we grew everything straight in the ground",
			"If you&#39;re on heavy clay",
		} {
			if !strings.Contains(content, want) {
				t.Errorf("content lacks %q:\n%s", want, content)
			}
		}
		for _, unwanted := range []string{"Archive", "Subscribe", "Copyright", "Mastodon"} {
			if strings.Contains(content, unwanted) {
				t.Errorf("content has the site's %q:\n%s", unwanted, content)
			}
		}
	})

	t.Run("relative image and link URLs become absolute", func(t *testing.T) {
		content, ok := Extract(page, read(t, "blog-post.html"))
		if !ok {
			t.Fatal("ok = false; want the post's body")
		}
		for _, want := range []string{
			`src="https://blog.example.com/2026/raised-beds/images/beds.jpg"`,
			`href="https://blog.example.com/2025/compost"`,
		} {
			if !strings.Contains(content, want) {
				t.Errorf("content lacks %s:\n%s", want, content)
			}
		}
	})

	for _, tt := range []struct{ name, file string }{
		{"a page with no article", "no-article.html"},
		{"a page with under 200 characters of text", "short.html"},
		{"an empty body", ""},
	} {
		t.Run(tt.name+" gives none", func(t *testing.T) {
			var body []byte
			if tt.file != "" {
				body = read(t, tt.file)
			}
			if content, ok := Extract(page, body); ok || content != "" {
				t.Errorf("Extract = %q, %v; want \"\", false", content, ok)
			}
		})
	}
}
