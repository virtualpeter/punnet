package history

import (
	"testing"
	"time"
)

func TestSeenDoesNotDuplicate(t *testing.T) {
	home := t.TempDir()
	f, err := Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	later := first.Add(24 * time.Hour)
	published := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	f.Seen("2026.11", "https://example.com/santa.dmg", "2026.11", false, time.Time{}, first)
	f.Seen("2026.11", "https://example.com/santa.dmg", "2026.11", false, published, later)
	if err := f.Save(home); err != nil {
		t.Fatal(err)
	}
	got, err := Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Versions) != 1 {
		t.Fatalf("versions %#v", got.Versions)
	}
	v := got.Versions[0]
	if !v.FirstSeenAt.Equal(first) {
		t.Fatalf("first_seen %s", v.FirstSeenAt)
	}
	if !v.LastSeenAt.Equal(later) {
		t.Fatalf("last_seen %s", v.LastSeenAt)
	}
	if !v.PublishedAt.Equal(published) {
		t.Fatalf("published %s", v.PublishedAt)
	}
}

func TestRemovedBuildKeepsStats(t *testing.T) {
	f := &File{ID: "santa"}
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	f.Seen("2026.10", "https://example.com/old.dmg", "2026.10", false, time.Time{}, now)
	f.RecordBuild("2026.10", Build{BuiltAt: now, Path: "/tmp/santa-2026.10.pkg", Origin: "vendor", SHA256: "abc", Size: 12})
	f.RecordRemoved("2026.10", "/tmp/santa-2026.10.pkg", now.Add(time.Hour))
	if _, ok := f.Versions[0].CurrentBuild(); ok {
		t.Fatal("removed build should not be current")
	}
	b := f.Versions[0].Builds[0]
	if b.SHA256 != "abc" || b.Size != 12 || b.RemovedAt.IsZero() {
		t.Fatalf("build %#v", b)
	}
}
