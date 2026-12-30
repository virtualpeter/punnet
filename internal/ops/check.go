package ops

import (
	"fmt"
	"time"

	"punnet/internal/check"
	"punnet/internal/recipe"
	"punnet/internal/state"
	"punnet/internal/track"
)

// CheckRow is one product check result.
type CheckRow struct {
	ID       string `json:"id"`
	Previous string `json:"previous,omitempty"`
	Current  string `json:"current,omitempty"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

func ApplyCheckResult(rec *state.Record, res check.Result, now time.Time) {
	rec.CheckedAt = now
	rec.Error = ""
	rec.UpstreamVersion = res.UpstreamVersion
	rec.UpstreamURL = res.UpstreamURL
	rec.Held = res.Held
	if res.Version != "" {
		rec.Version = res.Version
		rec.URL = res.URL
	}
}

func (e *Engine) Check(id string) ([]CheckRow, error) {
	var rows []CheckRow
	var failed int
	err := e.withLock(func() error {
		products, err := e.jobProducts(id)
		if err != nil {
			return err
		}
		for _, r := range products {
			if r.Check.Kind == "" {
				continue
			}
			start := e.beginProductLog(r.ID, "check")
			row, err := e.checkOneLocked(r)
			rows = append(rows, row)
			e.writeCheckLog(r.ID, row, false)
			status, errText := "ok", ""
			if err != nil {
				failed++
				status, errText = "error", err.Error()
			}
			e.finishProductLog(r.ID, "check", status, errText, start)
		}
		if failed > 0 {
			return fmt.Errorf("%d check(s) failed", failed)
		}
		return nil
	})
	return rows, err
}

// CheckProduct checks one expanded product ID with short state locks.
func (e *Engine) CheckProduct(id string) (CheckRow, error) {
	r, _, err := e.findExpanded(id)
	if err != nil {
		return CheckRow{}, err
	}
	if r.Check.Kind == "" {
		return CheckRow{ID: r.ID, Status: "error", Error: r.ID + " has no version check"}, fmt.Errorf("%s has no version check", r.ID)
	}
	start := e.beginProductLog(r.ID, "check")
	row, err := e.checkOne(r)
	e.writeCheckLog(r.ID, row, true)
	status := "ok"
	errText := ""
	if err != nil {
		status = "error"
		errText = err.Error()
	}
	e.finishProductLog(r.ID, "check", status, errText, start)
	return row, err
}

func (e *Engine) writeCheckLog(id string, row CheckRow, toEngine bool) {
	line := fmt.Sprintf("%s %s %s\n", row.ID, row.Status, row.Current)
	if row.Error != "" {
		line = fmt.Sprintf("%s %s %s\n", row.ID, row.Status, row.Error)
	}
	e.appendProductLog(id, "check", line)
	if toEngine && e.Log != nil {
		_, _ = e.log().Write([]byte(line))
	}
}

func (e *Engine) checkOne(r *recipe.Recipe) (CheckRow, error) {
	var prev state.Record
	if err := e.withLock(func() error {
		st, err := state.Load(e.Home)
		if err != nil {
			return err
		}
		prev, _ = st.Get(r.ID)
		return nil
	}); err != nil {
		return CheckRow{ID: r.ID, Status: "error", Error: err.Error()}, err
	}
	previous := prev.Version
	res, err := check.RunAt(e.client(), r, track.Current(r, prev.Version))
	now := time.Now().UTC()
	var row CheckRow
	saveErr := e.withLock(func() error {
		st, errLoad := state.Load(e.Home)
		if errLoad != nil {
			return errLoad
		}
		rec, _ := st.Get(r.ID)
		if err != nil {
			rec.CheckedAt = now
			rec.Error = err.Error()
			st.Put(r.ID, rec)
			row = CheckRow{ID: r.ID, Previous: previous, Status: "error", Error: err.Error()}
			return st.Save(e.Home)
		}
		ApplyCheckResult(&rec, res, now)
		if err := e.recordCheckHistory(r, res, now); err != nil {
			return err
		}
		row = checkRow(r.ID, previous, rec, res)
		st.Put(r.ID, rec)
		return st.Save(e.Home)
	})
	if saveErr != nil {
		return CheckRow{ID: r.ID, Status: "error", Error: saveErr.Error()}, saveErr
	}
	if err != nil {
		return row, err
	}
	return row, nil
}

func (e *Engine) checkOneLocked(r *recipe.Recipe) (CheckRow, error) {
	st, err := state.Load(e.Home)
	if err != nil {
		return CheckRow{ID: r.ID, Status: "error", Error: err.Error()}, err
	}
	prev, _ := st.Get(r.ID)
	previous := prev.Version
	res, err := check.RunAt(e.client(), r, track.Current(r, prev.Version))
	now := time.Now().UTC()
	if err != nil {
		prev.CheckedAt = now
		prev.Error = err.Error()
		st.Put(r.ID, prev)
		_ = st.Save(e.Home)
		return CheckRow{ID: r.ID, Previous: previous, Status: "error", Error: err.Error()}, err
	}
	ApplyCheckResult(&prev, res, now)
	if err := e.recordCheckHistory(r, res, now); err != nil {
		return CheckRow{ID: r.ID, Status: "error", Error: err.Error()}, err
	}
	st.Put(r.ID, prev)
	if err := st.Save(e.Home); err != nil {
		return CheckRow{ID: r.ID, Status: "error", Error: err.Error()}, err
	}
	return checkRow(r.ID, previous, prev, res), nil
}

func checkRow(id, previous string, rec state.Record, res check.Result) CheckRow {
	status := "current"
	if previous == "" && !res.Held {
		status = "new"
	} else if res.Held {
		status = "held"
		if res.UpstreamVersion != "" {
			status = "held " + res.UpstreamVersion
		}
	} else if previous != res.Version {
		status = "updated"
	}
	return CheckRow{ID: id, Previous: previous, Current: rec.Version, Status: status}
}
