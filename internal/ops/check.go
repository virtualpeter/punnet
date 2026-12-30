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
		lib, err := e.loadLibrary()
		if err != nil {
			return err
		}
		st, err := state.Load(e.Home)
		if err != nil {
			return err
		}
		for _, r := range recipe.ExpandAll(lib) {
			if !r.Matches(id) {
				continue
			}
			if r.Check.Kind == "" {
				continue
			}
			prev, _ := st.Get(r.ID)
			previous := prev.Version
			res, err := check.RunAt(e.client(), r, track.Current(r, prev.Version))
			now := time.Now().UTC()
			if err != nil {
				failed++
				prev.CheckedAt = now
				prev.Error = err.Error()
				st.Put(r.ID, prev)
				rows = append(rows, CheckRow{ID: r.ID, Previous: previous, Status: "error", Error: err.Error()})
				continue
			}
			ApplyCheckResult(&prev, res, now)
			if err := e.recordCheckHistory(r, res, now); err != nil {
				return err
			}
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
			st.Put(r.ID, prev)
			rows = append(rows, CheckRow{ID: r.ID, Previous: previous, Current: prev.Version, Status: status})
		}
		if err := st.Save(e.Home); err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("%d check(s) failed", failed)
		}
		return nil
	})
	return rows, err
}
