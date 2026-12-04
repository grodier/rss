package discovery

import (
	"bytes"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

// replacementChar stands in for what doesn't decode, and for NUL.
var replacementChar = []byte("\uFFFD")

// DecodePage returns an HTML page's body as UTF-8 without NUL bytes, which
// is what Postgres text takes and what ParsePage's results are stored as.
// The encoding is the one its byte order mark or contentType (the
// response's Content-Type) states; else UTF-8 when the body is valid UTF-8,
// since a page in a legacy encoding with any non-ASCII text almost never
// is, and a <meta> that says otherwise is more often wrong than the bytes;
// else what its <meta> charset says; else windows-1252, as browsers do.
// A byte order mark is dropped, and what doesn't decode, and NUL, becomes
// U+FFFD. A body that is already valid UTF-8 without NUL, as most are, is
// returned as is.
func DecodePage(body []byte, contentType string) []byte {
	enc, _, certain := charset.DetermineEncoding(body, contentType)
	if !certain && utf8.Valid(body) {
		return withoutNUL(body)
	}
	decoded, err := enc.NewDecoder().Bytes(body)
	if err != nil {
		decoded = body
	}
	// A UTF-8 byte order mark isn't removed by its decoder.
	decoded = bytes.TrimPrefix(decoded, []byte("\uFEFF"))
	return withoutNUL(bytes.ToValidUTF8(decoded, replacementChar))
}

// withoutNUL returns b with each NUL byte replaced by U+FFFD, or b itself
// when it has none.
func withoutNUL(b []byte) []byte {
	if bytes.IndexByte(b, 0) < 0 {
		return b
	}
	return bytes.ReplaceAll(b, []byte{0}, replacementChar)
}
