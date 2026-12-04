package discovery

import (
	"testing"
	"unicode/utf8"
)

func TestDecodePage(t *testing.T) {
	const latin1Cafe = "caf\xe9" // "café" in ISO-8859-1 and windows-1252
	tests := []struct {
		name        string
		body        string
		contentType string
		want        string
	}{
		{"UTF-8 stays as it is", "<p>café</p>", "text/html", "<p>café</p>"},
		{"UTF-8 without a Content-Type", "<p>café</p>", "", "<p>café</p>"},
		{"a charset in the Content-Type", "<p>" + latin1Cafe + "</p>", "text/html; charset=iso-8859-1", "<p>café</p>"},
		{"a charset in a meta", `<meta charset="windows-1252"><p>` + latin1Cafe + " \x93quoted\x94</p>", "text/html", `<meta charset="windows-1252"><p>café “quoted”</p>`},
		{"valid UTF-8 wins over a meta that says otherwise", `<meta charset="windows-1252"><p>café</p>`, "text/html", `<meta charset="windows-1252"><p>café</p>`},
		{"undeclared and not UTF-8 is windows-1252", "<p>" + latin1Cafe + "</p>", "text/html", "<p>café</p>"},
		{"invalid bytes in declared UTF-8", "<p>a\xffb</p>", "text/html; charset=utf-8", "<p>a\uFFFDb</p>"},
		{"NUL in UTF-8", "<p>a\x00b</p>", "text/html", "<p>a\uFFFDb</p>"},
		{"NUL in a legacy encoding", "<p>" + latin1Cafe + "\x00</p>", "text/html; charset=iso-8859-1", "<p>café\uFFFD</p>"},
		{"a UTF-8 byte order mark", "\xef\xbb\xbf<p>café</p>", "", "<p>café</p>"},
		{"empty", "", "text/html", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(DecodePage([]byte(tt.body), tt.contentType))
			if got != tt.want {
				t.Errorf("DecodePage = %q; want %q", got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("DecodePage = %q; not valid UTF-8", got)
			}
		})
	}
}
