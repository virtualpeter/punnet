package state

import (
	"testing"
	"time"
)

func TestSaveLoad(t *testing.T) {
	home := t.TempDir()
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	f.Put("santa", Record{Version: "2026.11", URL: "https://example.com/santa.dmg", CheckedAt: time.Unix(0, 0).UTC()})
	if err := f.Save(home); err != nil {
		t.Fatal(err)
	}
	got, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := got.Get("santa")
	if !ok || rec.Version != "2026.11" {
		t.Fatalf("got %#v", rec)
	}
}
