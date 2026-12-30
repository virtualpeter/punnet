package jobs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenRestoresFinishedJobs(t *testing.T) {
	home := t.TempDir()
	r, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	job, err := r.Start("check", "santa", func(log func(string)) error {
		log("santa ok\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, r, job.ID)

	got, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	list := got.List()
	if len(list) != 1 {
		t.Fatalf("jobs %#v", list)
	}
	if list[0].ID != job.ID || list[0].Status != StatusOK || list[0].Kind != "check" || list[0].Product != "santa" {
		t.Fatalf("restored %#v", list[0])
	}
	if list[0].Log != "santa ok\n" {
		t.Fatalf("log %q", list[0].Log)
	}
	if list[0].StartedAt.IsZero() || list[0].EndedAt.IsZero() {
		t.Fatalf("times %#v", list[0])
	}

	next, err := got.Start("build", "", func(log func(string)) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != "2" {
		t.Fatalf("next id %s", next.ID)
	}
	waitJob(t, got, next.ID)
}

func TestOpenMarksRunningJobInterrupted(t *testing.T) {
	home := t.TempDir()
	started := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC)
	raw := []byte(`{
  "seq": 4,
  "jobs": [
    {
      "id": "4",
      "kind": "build",
      "status": "running",
      "log": "working\n",
      "started_at": "2026-12-30T01:00:00Z"
    }
  ]
}
`)
	if err := os.WriteFile(filepath.Join(home, "jobs.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	list := r.List()
	if len(list) != 1 {
		t.Fatalf("jobs %#v", list)
	}
	if list[0].Status != StatusError || list[0].Error != "interrupted" {
		t.Fatalf("interrupted %#v", list[0])
	}
	if list[0].EndedAt.IsZero() || list[0].StartedAt != started {
		t.Fatalf("times %#v", list[0])
	}
	reloaded, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.List()[0].Status != StatusError {
		t.Fatalf("saved interrupt %#v", reloaded.List()[0])
	}
}

func waitJob(t *testing.T, r *Runner, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := r.Get(id)
		if ok && job.Status != StatusRunning && job.Status != StatusQueued {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s still running", id)
}
