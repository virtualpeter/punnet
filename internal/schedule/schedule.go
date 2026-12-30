package schedule

import (
	"sync"
	"time"
)

// Status is the last and next scheduled check.
type Status struct {
	Interval  string    `json:"interval"`
	AutoBuild bool      `json:"auto_build"`
	LastRun   time.Time `json:"last_run,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	NextRun   time.Time `json:"next_run,omitzero"`
	Running   bool      `json:"running"`
}

type Scheduler struct {
	mu       sync.Mutex
	interval time.Duration
	auto     bool
	last     time.Time
	lastErr  string
	next     time.Time
	running  bool
	stop     chan struct{}
	trigger  func() error
}

func New(interval time.Duration, auto bool, trigger func() error) *Scheduler {
	s := &Scheduler{
		interval: interval,
		auto:     auto,
		trigger:  trigger,
		stop:     make(chan struct{}),
	}
	if interval > 0 {
		s.next = time.Now().UTC().Add(interval)
	}
	return s
}

func (s *Scheduler) AutoBuild() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auto
}

func (s *Scheduler) Update(interval time.Duration, auto bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interval = interval
	s.auto = auto
	if interval > 0 {
		s.next = time.Now().UTC().Add(interval)
	} else {
		s.next = time.Time{}
	}
}

func (s *Scheduler) Snapshot() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	interval := ""
	if s.interval > 0 {
		interval = s.interval.String()
	}
	return Status{
		Interval:  interval,
		AutoBuild: s.auto,
		LastRun:   s.last,
		LastError: s.lastErr,
		NextRun:   s.next,
		Running:   s.running,
	}
}

func (s *Scheduler) Start() {
	go s.loop()
}

func (s *Scheduler) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
}

func (s *Scheduler) loop() {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-s.stop:
			return
		case now := <-tick.C:
			s.maybeRun(now.UTC())
		}
	}
}

func (s *Scheduler) maybeRun(now time.Time) {
	s.mu.Lock()
	if s.interval <= 0 || s.running || s.trigger == nil {
		s.mu.Unlock()
		return
	}
	if !s.next.IsZero() && now.Before(s.next) {
		s.mu.Unlock()
		return
	}
	s.running = true
	trigger := s.trigger
	interval := s.interval
	s.mu.Unlock()

	err := trigger()

	s.mu.Lock()
	s.running = false
	s.last = time.Now().UTC()
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.lastErr = ""
	}
	if interval > 0 {
		s.next = s.last.Add(interval)
	}
	s.mu.Unlock()
}

// Due reports whether a run should start. Used by tests.
func (s *Scheduler) Due(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.interval <= 0 || s.running {
		return false
	}
	return s.next.IsZero() || !now.Before(s.next)
}
