package jobs

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"punnet/internal/productlog"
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

func TestQueuedJobsResumeAfterRestart(t *testing.T) {
	home := t.TempDir()
	raw := []byte(`{
  "seq": 2,
  "jobs": [
    {
      "id": "2",
      "kind": "check",
      "product": "santa",
      "lane": "io",
      "status": "queued"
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
	if r.List()[0].Status != StatusQueued {
		t.Fatalf("queued %#v", r.List()[0])
	}
	r.Bind(func(job Job) (string, func(log func(string)) error, error) {
		return LaneIO, func(log func(string)) error {
			log("resumed\n")
			return nil
		}, nil
	})
	waitJob(t, r, "2")
	got, _ := r.Get("2")
	if got.Status != StatusOK || got.Log != "resumed\n" {
		t.Fatalf("resumed %#v", got)
	}
}

func TestEnqueueWhileRunning(t *testing.T) {
	r := New()
	started := make(chan struct{})
	release := make(chan struct{})
	first, err := r.Start("check", "santa", func(log func(string)) error {
		close(started)
		<-release
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	second, err := r.Start("check", "chrome", func(log func(string)) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("expected a second job")
	}
	close(release)
	waitJob(t, r, first.ID)
	waitJob(t, r, second.ID)
}

func TestParentJobWaitsForChildren(t *testing.T) {
	r := New()
	parent, err := r.Enqueue(Request{
		Kind:    "build",
		Product: "",
		Children: []Leaf{
			{Product: "santa", Lane: LaneIO, Fn: func(log func(string)) error {
				log("santa built\n")
				return nil
			}},
			{Product: "chrome", Lane: LaneIO, Fn: func(log func(string)) error {
				log("chrome built\n")
				return nil
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(parent.Children) != 2 {
		t.Fatalf("children %#v", parent)
	}
	waitJob(t, r, parent.ID)
	got, _ := r.Get(parent.ID)
	if got.Status != StatusOK {
		t.Fatalf("parent %#v", got)
	}
	if got.Log == "" {
		t.Fatalf("parent log %#v", got)
	}
	for _, id := range got.Children {
		child, _ := r.Get(id)
		if child.Status != StatusOK || child.Parent != parent.ID {
			t.Fatalf("child %#v", child)
		}
	}
}

func TestVendorJobsOverlapAndRebuildsDoNot(t *testing.T) {
	r := New()
	var ioNow, ioMax, cpuNow, cpuMax atomic.Int32
	track := func(now, max *atomic.Int32) func(func(string)) error {
		return func(log func(string)) error {
			n := now.Add(1)
			for {
				old := max.Load()
				if n <= old || max.CompareAndSwap(old, n) {
					break
				}
			}
			time.Sleep(80 * time.Millisecond)
			now.Add(-1)
			return nil
		}
	}
	var ids []string
	for _, product := range []string{"santa", "claude", "portal"} {
		job, err := r.Enqueue(Request{Kind: "build", Product: product, Lane: LaneIO, Fn: track(&ioNow, &ioMax)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
	}
	for _, product := range []string{"chrome", "firefox"} {
		job, err := r.Enqueue(Request{Kind: "build", Product: product, Lane: LaneRebuild, Fn: track(&cpuNow, &cpuMax)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
	}
	for _, id := range ids {
		waitJob(t, r, id)
	}
	if ioMax.Load() < 2 {
		t.Fatalf("vendor jobs did not overlap: %d", ioMax.Load())
	}
	if cpuMax.Load() != 1 {
		t.Fatalf("rebuild overlap %d", cpuMax.Load())
	}
}

func TestProductLogWrittenByEngineNotRequiredHere(t *testing.T) {
	home := t.TempDir()
	if err := productlog.Start(home, "santa", "", "build", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := productlog.Finish(home, "santa", "", "build", "ok", "", "built\n", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	got, err := productlog.Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Runs) != 1 || got.Runs[0].Log != "built\n" {
		t.Fatalf("log %#v", got.Runs)
	}
}

func waitJob(t *testing.T, r *Runner, id string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := r.Get(id)
		if ok && job.Status != StatusRunning && job.Status != StatusQueued {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s still running", id)
}
