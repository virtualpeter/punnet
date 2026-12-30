package jobs

import (
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"punnet/internal/productlog"
	"punnet/internal/store"
)

const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusOK      = "ok"
	StatusError   = "error"

	LaneIO      = "io"
	LaneRebuild = "rebuild"

	keepJobs = 50
	ioLimit  = 4
	maxLog   = 64 << 10
)

// Job is one check, build, inspect, or prune run.
type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Product    string    `json:"product,omitempty"`
	Parent     string    `json:"parent,omitempty"`
	Children   []string  `json:"children,omitempty"`
	Lane       string    `json:"lane,omitempty"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	Log        string    `json:"log,omitempty"`
	Force      bool      `json:"force,omitempty"`
	ForceCheck bool      `json:"force_check,omitempty"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	EndedAt    time.Time `json:"ended_at,omitzero"`
}

// Leaf is one product task under a parent job.
type Leaf struct {
	Product string
	Lane    string
	Fn      func(log func(string)) error
}

// Request enqueues a leaf job or a parent with children.
type Request struct {
	Kind       string
	Product    string
	Lane       string
	Force      bool
	ForceCheck bool
	Fn         func(log func(string)) error
	Children   []Leaf
}

// Dispatch recreates work for a queued job after restart.
type Dispatch func(job Job) (lane string, fn func(log func(string)) error, err error)

type Runner struct {
	mu       sync.Mutex
	home     string
	jobs     []*Job
	fns      map[string]func(log func(string)) error
	subs     map[chan Job]struct{}
	seq      int
	dispatch Dispatch
	ioRun    int
	cpuRun   int
	running  map[string]struct{}
}

func New() *Runner {
	return &Runner{
		subs:    map[chan Job]struct{}{},
		fns:     map[string]func(log func(string)) error{},
		running: map[string]struct{}{},
	}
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

// UseHome switches the on-disk job history. Queued or running jobs keep the current store.
func (r *Runner) UseHome(home string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busyLocked() {
		return fmt.Errorf("jobs are queued or running")
	}
	r.home = home
	r.jobs = nil
	r.seq = 0
	r.fns = map[string]func(log func(string)) error{}
	r.running = map[string]struct{}{}
	r.ioRun = 0
	r.cpuRun = 0
	if home == "" {
		return nil
	}
	return r.loadLocked()
}

// Bind sets the restart dispatcher and starts any queued work.
func (r *Runner) Bind(dispatch Dispatch) {
	r.mu.Lock()
	r.dispatch = dispatch
	r.mu.Unlock()
	r.kick()
}

func (r *Runner) List() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Job, 0, len(r.jobs))
	for i := len(r.jobs) - 1; i >= 0; i-- {
		out = append(out, r.snapshotLocked(r.jobs[i]))
	}
	return out
}

func (r *Runner) Current() *Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.jobs) - 1; i >= 0; i-- {
		if r.jobs[i].Status == StatusRunning {
			cp := r.snapshotLocked(r.jobs[i])
			return &cp
		}
	}
	return nil
}

func (r *Runner) Get(id string) (Job, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if job := r.findLocked(id); job != nil {
		return r.snapshotLocked(job), true
	}
	return Job{}, false
}

// Wait blocks until the job finishes.
func (r *Runner) Wait(id string) (Job, bool) {
	for {
		job, ok := r.Get(id)
		if !ok {
			return Job{}, false
		}
		if job.Status != StatusRunning && job.Status != StatusQueued {
			return job, true
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *Runner) Subscribe() chan Job {
	ch := make(chan Job, 64)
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

// Start enqueues a leaf job. The returned job is a snapshot.
func (r *Runner) Start(kind, product string, fn func(log func(string)) error) (Job, error) {
	return r.Enqueue(Request{Kind: kind, Product: product, Lane: LaneIO, Fn: fn})
}

// Enqueue adds a leaf or parent job. An identical queued or running job is returned.
func (r *Runner) Enqueue(req Request) (Job, error) {
	r.mu.Lock()
	if existing := r.activeLocked(req.Kind, req.Product); existing != nil && len(req.Children) == 0 {
		snap := r.snapshotLocked(existing)
		r.mu.Unlock()
		return snap, nil
	}
	if len(req.Children) > 0 {
		if existing := r.activeParentLocked(req.Kind, req.Product); existing != nil {
			snap := r.snapshotLocked(existing)
			r.mu.Unlock()
			return snap, nil
		}
	}

	parent := r.newJobLocked(req.Kind, req.Product, "", req.Lane, req.Force, req.ForceCheck)
	if len(req.Children) == 0 {
		if req.Fn == nil {
			r.mu.Unlock()
			return Job{}, fmt.Errorf("job function is required")
		}
		if parent.Lane == "" {
			parent.Lane = LaneIO
		}
		r.fns[parent.ID] = req.Fn
		r.jobs = append(r.jobs, parent)
		r.trimLocked()
		_ = r.saveLocked()
		snap := r.snapshotLocked(parent)
		r.publish(snap)
		r.mu.Unlock()
		r.kick()
		return snap, nil
	}

	parent.Status = StatusQueued
	for _, child := range req.Children {
		if existing := r.activeLocked(req.Kind, child.Product); existing != nil {
			parent.Children = append(parent.Children, existing.ID)
			continue
		}
		job := r.newJobLocked(req.Kind, child.Product, parent.ID, child.Lane, req.Force, req.ForceCheck)
		if job.Lane == "" {
			job.Lane = LaneIO
		}
		if child.Fn != nil {
			r.fns[job.ID] = child.Fn
		}
		r.jobs = append(r.jobs, job)
		parent.Children = append(parent.Children, job.ID)
	}
	r.jobs = append(r.jobs, parent)
	r.trimLocked()
	_ = r.saveLocked()
	snap := r.snapshotLocked(parent)
	r.publish(snap)
	r.refreshParentLocked(parent)
	r.mu.Unlock()
	r.kick()
	got, _ := r.Get(snap.ID)
	return got, nil
}

func (r *Runner) newJobLocked(kind, product, parent, lane string, force, forceCheck bool) *Job {
	r.seq++
	return &Job{
		ID:         fmt.Sprintf("%d", r.seq),
		Kind:       kind,
		Product:    product,
		Parent:     parent,
		Lane:       lane,
		Status:     StatusQueued,
		Force:      force,
		ForceCheck: forceCheck,
	}
}

func (r *Runner) kick() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, job := range r.jobs {
		if job.Status != StatusQueued || len(job.Children) > 0 {
			continue
		}
		if _, busy := r.running[job.ID]; busy {
			continue
		}
		if r.productBusyLocked(job) {
			continue
		}
		lane := job.Lane
		if lane == "" {
			lane = LaneIO
		}
		if lane == LaneRebuild {
			if r.cpuRun >= 1 {
				continue
			}
		} else if r.ioRun >= ioLimit {
			continue
		}
		fn := r.fns[job.ID]
		if fn == nil && r.dispatch != nil {
			gotLane, gotFn, err := r.dispatch(*job)
			if err != nil {
				r.finishLocked(job, err)
				continue
			}
			if gotLane != "" {
				job.Lane = gotLane
				lane = gotLane
			}
			fn = gotFn
			r.fns[job.ID] = fn
		}
		if fn == nil {
			continue
		}
		r.startLocked(job, fn, lane)
	}
}

func (r *Runner) startLocked(job *Job, fn func(log func(string)) error, lane string) {
	job.Status = StatusRunning
	job.StartedAt = time.Now().UTC()
	r.running[job.ID] = struct{}{}
	if lane == LaneRebuild {
		r.cpuRun++
	} else {
		r.ioRun++
	}
	if job.Parent != "" {
		if parent := r.findLocked(job.Parent); parent != nil {
			r.refreshParentLocked(parent)
		}
	}
	_ = r.saveLocked()
	snap := r.snapshotLocked(job)
	r.publish(snap)
	go r.run(job.ID, fn, lane)
}

func (r *Runner) run(id string, fn func(log func(string)) error, lane string) {
	err := fn(func(line string) {
		r.mu.Lock()
		job := r.findLocked(id)
		if job == nil {
			r.mu.Unlock()
			return
		}
		job.Log = capLog(job.Log + line)
		_ = r.saveLocked()
		snap := r.snapshotLocked(job)
		r.publish(snap)
		r.mu.Unlock()
	})
	r.mu.Lock()
	job := r.findLocked(id)
	if job != nil {
		r.finishLocked(job, err)
	}
	delete(r.running, id)
	if lane == LaneRebuild {
		if r.cpuRun > 0 {
			r.cpuRun--
		}
	} else if r.ioRun > 0 {
		r.ioRun--
	}
	r.mu.Unlock()
	r.kick()
}

func (r *Runner) finishLocked(job *Job, err error) {
	job.EndedAt = time.Now().UTC()
	if err != nil {
		job.Status = StatusError
		job.Error = err.Error()
		if job.Log == "" || job.Log[len(job.Log)-1] != '\n' {
			job.Log += "\n"
		}
		job.Log += err.Error() + "\n"
	} else {
		job.Status = StatusOK
	}
	if saveErr := r.saveLocked(); saveErr != nil {
		job.Log += "persist jobs: " + saveErr.Error() + "\n"
	}
	snap := r.snapshotLocked(job)
	r.publish(snap)
	if job.Parent != "" {
		if parent := r.findLocked(job.Parent); parent != nil {
			r.refreshParentLocked(parent)
		}
	}
}

func (r *Runner) refreshParentLocked(parent *Job) {
	if parent == nil || len(parent.Children) == 0 {
		return
	}
	var (
		queued, running, failed int
		summary                 string
	)
	for _, id := range parent.Children {
		child := r.findLocked(id)
		if child == nil {
			continue
		}
		switch child.Status {
		case StatusQueued:
			queued++
		case StatusRunning:
			running++
		case StatusError:
			failed++
		}
		if child.Status != StatusQueued && child.Status != StatusRunning {
			line := child.Product + " " + child.Status
			if child.Error != "" {
				line += " " + child.Error
			}
			summary += line + "\n"
		}
	}
	parent.Log = summary
	switch {
	case running > 0 || (queued > 0 && queued < len(parent.Children)):
		parent.Status = StatusRunning
		if parent.StartedAt.IsZero() {
			parent.StartedAt = time.Now().UTC()
		}
	case queued == len(parent.Children):
		parent.Status = StatusQueued
	default:
		parent.EndedAt = time.Now().UTC()
		if parent.StartedAt.IsZero() {
			parent.StartedAt = parent.EndedAt
		}
		if failed > 0 {
			parent.Status = StatusError
			parent.Error = fmt.Sprintf("%d child job(s) failed", failed)
		} else {
			parent.Status = StatusOK
			parent.Error = ""
		}
	}
	_ = r.saveLocked()
	r.publish(r.snapshotLocked(parent))
}

func (r *Runner) loadLocked() error {
	db, err := store.Open(r.home)
	if err != nil {
		return err
	}
	if seq, err := db.Meta("job_seq"); err != nil {
		return err
	} else if n, err := strconv.Atoi(seq); err == nil {
		r.seq = n
	}
	rows, err := db.SQL.Query(`SELECT id, kind, product, parent, lane, status, error, log, force, force_check, started_at, ended_at
		FROM jobs ORDER BY position, id`)
	if err != nil {
		return err
	}
	changed := false
	now := time.Now().UTC()
	var interrupted []*Job
	for rows.Next() {
		var (
			job                Job
			force, forceCheck  int
			startedAt, endedAt string
		)
		if err := rows.Scan(&job.ID, &job.Kind, &job.Product, &job.Parent, &job.Lane, &job.Status, &job.Error, &job.Log,
			&force, &forceCheck, &startedAt, &endedAt); err != nil {
			rows.Close()
			return err
		}
		job.Force = store.IntBool(force)
		job.ForceCheck = store.IntBool(forceCheck)
		job.StartedAt = store.ParseTime(startedAt)
		job.EndedAt = store.ParseTime(endedAt)
		if id, err := strconv.Atoi(job.ID); err == nil && id > r.seq {
			r.seq = id
		}
		if job.Status == StatusRunning {
			job.Status = StatusError
			job.Error = "interrupted"
			if job.EndedAt.IsZero() {
				job.EndedAt = now
			}
			if job.Log != "" && job.Log[len(job.Log)-1] != '\n' {
				job.Log += "\n"
			}
			job.Log += "interrupted\n"
			changed = true
		}
		cp := job
		r.jobs = append(r.jobs, &cp)
		if job.Error == "interrupted" && job.Product != "" {
			interrupted = append(interrupted, r.jobs[len(r.jobs)-1])
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	childRows, err := db.SQL.Query(`SELECT parent_id, child_id FROM job_children ORDER BY parent_id, position`)
	if err != nil {
		return err
	}
	children := map[string][]string{}
	for childRows.Next() {
		var parent, child string
		if err := childRows.Scan(&parent, &child); err != nil {
			childRows.Close()
			return err
		}
		children[parent] = append(children[parent], child)
	}
	if err := childRows.Err(); err != nil {
		childRows.Close()
		return err
	}
	if err := childRows.Close(); err != nil {
		return err
	}
	for _, job := range r.jobs {
		job.Children = children[job.ID]
	}
	for _, job := range interrupted {
		_ = productlog.Finish(r.home, job.Product, "", job.Kind, job.Status, job.Error, job.Log, job.EndedAt)
	}
	for _, job := range r.jobs {
		if len(job.Children) > 0 {
			r.refreshParentLocked(job)
		}
	}
	r.trimLocked()
	if changed {
		return r.saveLocked()
	}
	return nil
}

func (r *Runner) saveLocked() error {
	if r.home == "" {
		return nil
	}
	db, err := store.Open(r.home)
	if err != nil {
		return err
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM job_children`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM jobs`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('job_seq', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(r.seq)); err != nil {
		return err
	}
	for i, job := range r.jobs {
		if _, err := tx.Exec(`INSERT INTO jobs (
			id, kind, product, parent, lane, status, error, log, force, force_check, started_at, ended_at, position
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			job.ID, job.Kind, job.Product, job.Parent, job.Lane, job.Status, job.Error, job.Log,
			store.BoolInt(job.Force), store.BoolInt(job.ForceCheck), store.FormatTime(job.StartedAt), store.FormatTime(job.EndedAt), i,
		); err != nil {
			return err
		}
		for j, child := range job.Children {
			if _, err := tx.Exec(`INSERT INTO job_children (parent_id, child_id, position) VALUES (?, ?, ?)`, job.ID, child, j); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (r *Runner) snapshotLocked(job *Job) Job {
	cp := *job
	if len(job.Children) > 0 {
		cp.Children = append([]string(nil), job.Children...)
	}
	return cp
}

func (r *Runner) findLocked(id string) *Job {
	for _, job := range r.jobs {
		if job.ID == id {
			return job
		}
	}
	return nil
}

func (r *Runner) activeLocked(kind, product string) *Job {
	if product == "" {
		return nil
	}
	for i := len(r.jobs) - 1; i >= 0; i-- {
		job := r.jobs[i]
		if job.Kind == kind && job.Product == product && len(job.Children) == 0 && (job.Status == StatusQueued || job.Status == StatusRunning) {
			return job
		}
	}
	return nil
}

func (r *Runner) activeParentLocked(kind, product string) *Job {
	for i := len(r.jobs) - 1; i >= 0; i-- {
		job := r.jobs[i]
		if job.Kind == kind && job.Product == product && len(job.Children) > 0 && (job.Status == StatusQueued || job.Status == StatusRunning) {
			return job
		}
	}
	return nil
}

func (r *Runner) productBusyLocked(job *Job) bool {
	if job.Product == "" {
		return false
	}
	for _, other := range r.jobs {
		if other.ID == job.ID {
			continue
		}
		if other.Product == job.Product && other.Kind == job.Kind && other.Status == StatusRunning {
			return true
		}
	}
	return false
}

func (r *Runner) busyLocked() bool {
	for _, job := range r.jobs {
		if job.Status == StatusQueued || job.Status == StatusRunning {
			return true
		}
	}
	return false
}

func (r *Runner) trimLocked() {
	var top []*Job
	for _, job := range r.jobs {
		if job.Parent == "" {
			top = append(top, job)
		}
	}
	if len(top) <= keepJobs {
		return
	}
	drop := map[string]struct{}{}
	for _, job := range top[:len(top)-keepJobs] {
		if job.Status == StatusQueued || job.Status == StatusRunning {
			continue
		}
		drop[job.ID] = struct{}{}
		for _, id := range job.Children {
			drop[id] = struct{}{}
		}
	}
	if len(drop) == 0 {
		return
	}
	kept := r.jobs[:0]
	for _, job := range r.jobs {
		if _, ok := drop[job.ID]; ok {
			delete(r.fns, job.ID)
			continue
		}
		kept = append(kept, job)
	}
	r.jobs = kept
}

func capLog(s string) string {
	if len(s) > maxLog {
		return s[len(s)-maxLog:]
	}
	return s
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
