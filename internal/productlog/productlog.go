package productlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	keepRuns = 20
	maxLog   = 64 << 10
)

// Run is one check, build, inspect, or prune log for a product.
type Run struct {
	JobID     string    `json:"job_id,omitempty"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Log       string    `json:"log,omitempty"`
	StartedAt time.Time `json:"started_at,omitzero"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
}

// File is the durable log history for one product ID.
type File struct {
	ID   string `json:"id"`
	Runs []Run  `json:"runs"`
}

var mu sync.Mutex

func Dir(home string) string {
	return filepath.Join(home, "logs")
}

func Path(home, id string) string {
	return filepath.Join(Dir(home), id+".json")
}

func Load(home, id string) (*File, error) {
	data, err := os.ReadFile(Path(home, id))
	if err != nil {
		if os.IsNotExist(err) {
			return &File{ID: id, Runs: []Run{}}, nil
		}
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.ID == "" {
		f.ID = id
	}
	if f.Runs == nil {
		f.Runs = []Run{}
	}
	return &f, nil
}

func (f *File) Save(home string) error {
	if err := os.MkdirAll(Dir(home), 0o755); err != nil {
		return err
	}
	if f.Runs == nil {
		f.Runs = []Run{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := Path(home, f.ID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(home, f.ID))
}

// LatestFirst returns runs newest first.
func (f *File) LatestFirst() []Run {
	out := make([]Run, 0, len(f.Runs))
	for i := len(f.Runs) - 1; i >= 0; i-- {
		out = append(out, f.Runs[i])
	}
	return out
}

// Start records a new run and returns its index.
func Start(home, id, jobID, kind string, started time.Time) error {
	if home == "" || id == "" {
		return nil
	}
	if started.IsZero() {
		started = time.Now().UTC()
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := Load(home, id)
	if err != nil {
		return err
	}
	f.Runs = append(f.Runs, Run{
		JobID:     jobID,
		Kind:      kind,
		Status:    "running",
		StartedAt: started.UTC(),
	})
	trim(f)
	return f.Save(home)
}

// Append adds text to the matching run, creating one if needed.
func Append(home, id, jobID, kind, text string) error {
	if home == "" || id == "" || text == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := Load(home, id)
	if err != nil {
		return err
	}
	run := findRun(f, jobID, kind)
	if run == nil {
		f.Runs = append(f.Runs, Run{
			JobID:     jobID,
			Kind:      kind,
			Status:    "running",
			StartedAt: time.Now().UTC(),
		})
		run = &f.Runs[len(f.Runs)-1]
	}
	run.Log = capLog(run.Log + text)
	trim(f)
	return f.Save(home)
}

// Finish updates the matching run with its final status.
func Finish(home, id, jobID, kind, status, errText, logText string, ended time.Time) error {
	if home == "" || id == "" {
		return nil
	}
	if ended.IsZero() {
		ended = time.Now().UTC()
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := Load(home, id)
	if err != nil {
		return err
	}
	run := findRun(f, jobID, kind)
	if run == nil {
		f.Runs = append(f.Runs, Run{
			JobID:     jobID,
			Kind:      kind,
			StartedAt: ended.UTC(),
		})
		run = &f.Runs[len(f.Runs)-1]
	}
	run.Status = status
	run.Error = errText
	if logText != "" {
		run.Log = capLog(logText)
	}
	run.EndedAt = ended.UTC()
	trim(f)
	return f.Save(home)
}

func findRun(f *File, jobID, kind string) *Run {
	for i := len(f.Runs) - 1; i >= 0; i-- {
		run := &f.Runs[i]
		if jobID != "" && run.JobID == jobID {
			return run
		}
		if jobID == "" && run.Kind == kind && run.EndedAt.IsZero() {
			return run
		}
	}
	return nil
}

func trim(f *File) {
	if len(f.Runs) > keepRuns {
		f.Runs = f.Runs[len(f.Runs)-keepRuns:]
	}
}

func capLog(s string) string {
	if len(s) > maxLog {
		return s[len(s)-maxLog:]
	}
	return s
}
