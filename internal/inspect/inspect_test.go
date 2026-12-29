package inspect

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSignedPackage(t *testing.T) {
	text := `Package "santa-2026.11.pkg":
   Status: signed by a developer certificate issued by Apple for distribution
   Signed with a trusted timestamp on: 2026-12-16 21:57:03 +0000
   Certificate Chain:
    1. Developer ID Installer: North Pole Security, Inc. (ZMCG7MLDV9)
       Expires: 2031-09-17 00:00:00 +0000
`
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	got := parseSignature(text, nil, now)
	if got.Status != "signed" || got.Signed == nil || !*got.Signed {
		t.Fatalf("signed %#v", got)
	}
	if got.TeamID != "ZMCG7MLDV9" {
		t.Fatalf("team %q", got.TeamID)
	}
	if got.Signer != "Developer ID Installer: North Pole Security, Inc." {
		t.Fatalf("signer %q", got.Signer)
	}
	if got.CertExpiresAt.IsZero() {
		t.Fatal("missing cert expiry")
	}
}

func TestParseUnsignedPackage(t *testing.T) {
	text := `Package "google-chrome-159.0.8154.113.pkg":
   Status: no signature
`
	got := parseSignature(text, os.ErrInvalid, time.Now().UTC())
	if got.Status != "unsigned" || got.Signed == nil || *got.Signed {
		t.Fatalf("unsigned %#v", got)
	}
}

func TestRunHashesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.pkg")
	if err := os.WriteFile(path, []byte("pkg"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Run(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.SHA256 == "" || got.Size != 3 {
		t.Fatalf("hash %#v", got)
	}
	if got.Inspect.Status == "" {
		t.Fatal("missing inspect status")
	}
}
