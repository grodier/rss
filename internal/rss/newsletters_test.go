package rss

import "testing"

func TestConfirmKey(t *testing.T) {
	tests := []struct{ addr, want string }{
		// A publisher's own domain: its organizational domain, so a
		// confirmation and its newsletter match from different addresses.
		{"hello@fieldnotes.example", "fieldnotes.example"},
		{"news@mail.example.co.uk", "example.co.uk"},
		// A shared sending domain: the address, so one platform's
		// newsletters don't match each other's confirmations.
		{"MorningLedger@Substack.com", "morningledger@substack.com"},
		{"hello@news.beehiiv.com", "hello@news.beehiiv.com"},
		{"sam@gmail.com", "sam@gmail.com"},
		{"no-domain", "no-domain"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := ConfirmKey(tt.addr); got != tt.want {
			t.Errorf("ConfirmKey(%q) = %q, want %q", tt.addr, got, tt.want)
		}
	}
}
