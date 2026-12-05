package discovery

import (
	"bufio"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
)

var updateSiteKeys = flag.Bool("update-sitekeys", false, "rewrite testdata/sitekeys.golden after bumping SiteKeyRulesVersion")

// TestSiteKeyRulesVersion keys a fixed corpus of addresses (testdata/
// sitekeys.golden, from the addresses the tests used when it was written)
// and fails when any key changes while SiteKeyRulesVersion stays the same,
// since stored sites are re-keyed only when the version moves. After bumping
// it, rewrite the golden file with go test ./internal/discovery
// -run TestSiteKeyRulesVersion -update-sitekeys.
func TestSiteKeyRulesVersion(t *testing.T) {
	const path = "testdata/sitekeys.golden"
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Scan()
	version, err := strconv.Atoi(strings.TrimPrefix(sc.Text(), "version "))
	if err != nil {
		t.Fatalf("%s: first line %q, want \"version N\"", path, sc.Text())
	}
	var (
		out     strings.Builder
		changed []string
	)
	fmt.Fprintf(&out, "version %d\n", SiteKeyRulesVersion)
	for sc.Scan() {
		addr, want, _ := strings.Cut(sc.Text(), "\t")
		u, err := url.Parse(addr)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got := SiteKey(u)
		fmt.Fprintf(&out, "%s\t%s\n", addr, got)
		if got != want {
			changed = append(changed, fmt.Sprintf("%s: %q, was %q", addr, got, want))
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	switch {
	case *updateSiteKeys && version == SiteKeyRulesVersion && len(changed) > 0:
		t.Fatalf("keys changed but SiteKeyRulesVersion is still %d: bump it first", version)
	case *updateSiteKeys:
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	case len(changed) > 0 && version == SiteKeyRulesVersion:
		t.Errorf("SiteKey's rules changed what %d addresses key as, but SiteKeyRulesVersion is still %d: bump it, so the next deploy re-keys stored sites, then run with -update-sitekeys:\n%s", len(changed), version, strings.Join(changed, "\n"))
	case version != SiteKeyRulesVersion:
		t.Errorf("SiteKeyRulesVersion is %d but %s was written for %d: run with -update-sitekeys", SiteKeyRulesVersion, path, version)
	}
}
