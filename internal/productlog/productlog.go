package productlog

import (
	"path/filepath"
	"sync"
	"time"

	"punnet/internal/store"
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
	if home == "" {
		return &File{ID: id, Runs: []Run{}}, nil
	}
	db, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	rows, err := db.SQL.Query(`SELECT job_id, kind, status, error, log, started_at, ended_at
		FROM product_runs WHERE product_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f := &File{ID: id, Runs: []Run{}}
	for rows.Next() {
		var (
			run                Run
			startedAt, endedAt string
		)
		if err := rows.Scan(&run.JobID, &run.Kind, &run.Status, &run.Error, &run.Log, &startedAt, &endedAt); err != nil {
			return nil, err
		}
		run.StartedAt = store.ParseTime(startedAt)
		run.EndedAt = store.ParseTime(endedAt)
		f.Runs = append(f.Runs, run)
	}
	return f, rows.Err()
}

func (f *File) Save(home string) error {
	if home == "" {
		return nil
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	if f.Runs == nil {
		f.Runs = []Run{}
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM product_runs WHERE product_id = ?`, f.ID); err != nil {
		return err
	}
	for _, run := range f.Runs {
		if _, err := tx.Exec(`INSERT INTO product_runs (
			product_id, job_id, kind, status, error, log, started_at, ended_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, run.JobID, run.Kind, run.Status, run.Error, run.Log, store.FormatTime(run.StartedAt), store.FormatTime(run.EndedAt),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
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
