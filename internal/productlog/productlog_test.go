package productlog

import (
	"testing"
	"time"
)

func TestStartAppendFinishKeepsLastRuns(t *testing.T) {
	home := t.TempDir()
	started := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC)
	if err := Start(home, "santa", "7", "build", started); err != nil {
		t.Fatal(err)
	}
	if err := Append(home, "santa", "7", "build", "crate ok\n"); err != nil {
		t.Fatal(err)
	}
	if err := Finish(home, "santa", "7", "build", "ok", "", "crate ok\n", started.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Runs) != 1 || got.Runs[0].Log != "crate ok\n" || got.Runs[0].Status != "ok" {
		t.Fatalf("run %#v", got.Runs)
	}

	for i := 0; i < 25; i++ {
		id := string(rune('a' + i%26))
		if err := Start(home, "santa", id, "check", started); err != nil {
			t.Fatal(err)
		}
		if err := Finish(home, "santa", id, "check", "ok", "", "ok\n", started); err != nil {
			t.Fatal(err)
		}
	}
	got, err = Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Runs) != keepRuns {
		t.Fatalf("kept %d", len(got.Runs))
	}
	latest := got.LatestFirst()
	if latest[0].Kind != "check" {
		t.Fatalf("latest %#v", latest[0])
	}
}
