package rss

import (
	"strings"
	"testing"
)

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

func TestConfirmationMatchesSignup(t *testing.T) {
	confirmation := func(from, link string) HeldEmail {
		return HeldEmail{Kind: HeldConfirmation, FromAddress: from, ActionURL: link}
	}
	tests := []struct {
		name       string
		h          HeldEmail
		signupHost string
		want       bool
	}{
		{"the same host", confirmation("hello@fieldnotes.example", "https://fieldnotes.example/confirm?t=1"), "fieldnotes.example", true},
		{"the same host with www.", confirmation("hello@fieldnotes.example", "https://www.fieldnotes.example/confirm"), "www.fieldnotes.example", true},
		{"the same host on a shared domain", confirmation("morningledger@substack.com", "https://morningledger.substack.com/confirm"), "morningledger.substack.com", true},
		{"its link on the organizational domain", confirmation("hello@other.example", "https://news.fieldnotes.example/c/1"), "fieldnotes.example", true},
		{"its sender on the organizational domain", confirmation("hello@mail.fieldnotes.example", "https://click.tracker.example/c/1"), "fieldnotes.example", true},
		{"another publication on a shared domain", confirmation("other@substack.com", "https://other.substack.com/confirm"), "morningledger.substack.com", false},
		{"a shared sender for a shared sign-up page", confirmation("hello@kit.com", "https://app.kit.com/confirm"), "fieldnotes.kit.com", false},
		{"another domain", confirmation("hello@elsewhere.example", "https://elsewhere.example/confirm"), "fieldnotes.example", false},
		{"a bare shared sending domain", confirmation("alice@substack.com", "https://substack.com/redirect/abc"), "substack.com", false},
		{"a platform's generic form host", confirmation("hello@fieldnotes.example", "https://app.kit.com/confirm"), "app.kit.com", false},
		{"no link", confirmation("hello@fieldnotes.example", ""), "fieldnotes.example", false},
		{"an empty sign-up host", confirmation("hello@fieldnotes.example", "https://fieldnotes.example/confirm"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ConfirmationMatchesSignup(tt.h, tt.signupHost); got != tt.want {
				t.Errorf("ConfirmationMatchesSignup(%q, %q) = %v, want %v", tt.h.ActionURL, tt.signupHost, got, tt.want)
			}
		})
	}
}

func TestSenderMatchesSignup(t *testing.T) {
	tests := []struct {
		addr, signupHost string
		want             bool
	}{
		{"hello@mail.fieldnotes.example", "fieldnotes.example", true},
		{"hello@fieldnotes.example", "www.fieldnotes.example", true},
		{"hello@elsewhere.example", "fieldnotes.example", false},
		{"morningledger@substack.com", "morningledger.substack.com", false}, // matched by its confirmation instead
		{"hello@fieldnotes.example", "", false},
	}
	for _, tt := range tests {
		if got := SenderMatchesSignup(tt.addr, tt.signupHost); got != tt.want {
			t.Errorf("SenderMatchesSignup(%q, %q) = %v, want %v", tt.addr, tt.signupHost, got, tt.want)
		}
	}
}

func TestIsInternalSite(t *testing.T) {
	for host, want := range map[string]bool{"newsletters": true, "clippings": true, "example.com": false, "": false} {
		if got := IsInternalSite(host); got != want {
			t.Errorf("IsInternalSite(%q) = %v, want %v", host, got, want)
		}
	}
	if want := "'" + strings.Join(internalSiteHosts, "', '") + "'"; InternalSiteHostsSQL != want {
		t.Errorf("InternalSiteHostsSQL = %s, want %s", InternalSiteHostsSQL, want)
	}
}
