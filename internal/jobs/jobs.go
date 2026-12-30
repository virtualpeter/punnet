package jobs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusOK      = "ok"
	StatusError   = "error"

	keepJobs = 50
)

// Job is one check, build, inspect, or prune run.
type Job struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Product   string    `json:"product,omitempty"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Log       string    `json:"log,omitempty"`
	StartedAt time.Time `json:"started_at,omitzero"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
}

type storeFile struct {
	Seq  int   `json:"seq"`
	Jobs []Job `json:"jobs"`
}

type Runner struct {
	mu      sync.Mutex
	home    string
	jobs    []*Job
	current *Job
	subs    map[chan Job]struct{}
	seq     int
}

func New() *Runner {
	return &Runner{subs: map[chan Job]struct{}{}}
}

func Path(home string) string {
	return filepath.Join(home, "jobs.json")
}

// Open loads persisted jobs from home. An empty home keeps history in memory.
func Open(home string) (*Runner, error) {
	r := New()
	if err := r.UseHome(home); err != nil {
		return nil, err
	}
	return r, nil
}

// UseHome switches the on-disk job history. A running job keeps the current store.
func (r *Runner) UseHome(home string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != nil {
		return nil
	}
	r.home = home
	r.jobs = nil
	r.seq = 0
	if home == "" {
		return nil
	}
	return r.loadLocked()
}

func (r *Runner) List() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Job, 0, len(r.jobs))
	for i := len(r.jobs) - 1; i >= 0; i-- {
		out = append(out, *r.jobs[i])
	}
	return out
}

func (r *Runner) Current() *Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return nil
	}
	cp := *r.current
	return &cp
}

func (r *Runner) Get(id string) (Job, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.ID == id {
			return *j, true
		}
	}
	return Job{}, false
}

func (r *Runner) Subscribe() chan Job {
	ch := make(chan Job, 16)
	r.mu.Lock()
	r.subs[ch] = struct{}{}
	r.mu.Unlock()
	return ch
}

func (r *Runner) Unsubscribe(ch chan Job) {
	r.mu.Lock()
	if _, ok := r.subs[ch]; ok {
		delete(r.subs, ch)
		close(ch)
	}
	r.mu.Unlock()
}

func (r *Runner) publish(j Job) {
	for ch := range r.subs {
		select {
		case ch <- j:
		default:
		}
	}
}

// Start runs fn if no job is active. The returned job is a snapshot.
func (r *Runner) Start(kind, product string, fn func(log func(string)) error) (Job, error) {
	r.mu.Lock()
	if r.current != nil {
		r.mu.Unlock()
		return Job{}, fmt.Errorf("a job is already running")
	}
	r.seq++
	job := &Job{
		ID:        fmt.Sprintf("%d", r.seq),
		Kind:      kind,
		Product:   product,
		Status:    StatusRunning,
		StartedAt: time.Now().UTC(),
	}
	r.current = job
	r.jobs = append(r.jobs, job)
	if len(r.jobs) > keepJobs {
		r.jobs = r.jobs[len(r.jobs)-keepJobs:]
	}
	if err := r.saveLocked(); err != nil {
		job.Log += "persist jobs: " + err.Error() + "\n"
	}
	snap := *job
	r.publish(snap)
	r.mu.Unlock()

	go func() {
		err := fn(func(line string) {
			r.mu.Lock()
			job.Log += line
			if len(job.Log) > 64<<10 {
				job.Log = job.Log[len(job.Log)-(64<<10):]
			}
			snap := *job
			r.publish(snap)
			r.mu.Unlock()
		})
		r.mu.Lock()
		job.EndedAt = time.Now().UTC()
		if err != nil {
			job.Status = StatusError
			job.Error = err.Error()
			job.Log += err.Error() + "\n"
		} else {
			job.Status = StatusOK
		}
		if saveErr := r.saveLocked(); saveErr != nil {
			job.Log += "persist jobs: " + saveErr.Error() + "\n"
		}
		snap := *job
		r.current = nil
		r.publish(snap)
		r.mu.Unlock()
	}()
	return snap, nil
}

func (r *Runner) loadLocked() error {
	data, err := os.ReadFile(Path(r.home))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var stored storeFile
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	r.seq = stored.Seq
	interrupted := false
	now := time.Now().UTC()
	for i := range stored.Jobs {
		job := stored.Jobs[i]
		if id, err := strconv.Atoi(job.ID); err == nil && id > r.seq {
			r.seq = id
		}
		if job.Status == StatusRunning || job.Status == StatusQueued {
			job.Status = StatusError
			job.Error = "interrupted"
			if job.EndedAt.IsZero() {
				job.EndedAt = now
			}
			if job.Log != "" && job.Log[len(job.Log)-1] != '\n' {
				job.Log += "\n"
			}
			job.Log += "interrupted\n"
			interrupted = true
		}
		cp := job
		r.jobs = append(r.jobs, &cp)
	}
	if len(r.jobs) > keepJobs {
		r.jobs = r.jobs[len(r.jobs)-keepJobs:]
	}
	if interrupted {
		return r.saveLocked()
	}
	return nil
}

func (r *Runner) saveLocked() error {
	if r.home == "" {
		return nil
	}
	if err := os.MkdirAll(r.home, 0o755); err != nil {
		return err
	}
	stored := storeFile{Seq: r.seq, Jobs: make([]Job, 0, len(r.jobs))}
	for _, job := range r.jobs {
		stored.Jobs = append(stored.Jobs, *job)
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := Path(r.home) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(r.home))
}

type logWriter struct {
	write func(string)
}

func (w logWriter) Write(p []byte) (int, error) {
	w.write(string(p))
	return len(p), nil
}

func LogWriter(log func(string)) logWriter {
	return logWriter{write: log}
}
