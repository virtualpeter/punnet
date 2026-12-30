package ops

import (
	"fmt"
	"io"
	"strings"
	"time"

	"punnet/internal/build"
	"punnet/internal/check"
	"punnet/internal/recipe"
	"punnet/internal/state"
	"punnet/internal/track"
)

// BuildOpts controls a build run.
type BuildOpts struct {
	ID         string
	OutDir     string
	ForceCheck bool
	Force      bool
}

// BuildRow is one product build result.
type BuildRow struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Status  string `json:"status"`
	Pkg     string `json:"pkg,omitempty"`
	Error   string `json:"error,omitempty"`
}

func TrackName(r *recipe.Recipe) string {
	if r.Track.Line != "" {
		return r.Track.Within + " " + r.Track.Line
	}
	if r.Track.Within != "" {
		return r.Track.Within
	}
	return "latest"
}

func (e *Engine) resolveBuildSource(r *recipe.Recipe, rec state.Record, forceCheck bool) (string, string, state.Record, error) {
	if forceCheck || rec.Version == "" || rec.URL == "" {
		res, err := check.RunAt(e.client(), r, track.Current(r, rec.Version))
		now := time.Now().UTC()
		if err != nil {
			rec.CheckedAt = now
			rec.Error = err.Error()
			return "", "", rec, err
		}
		ApplyCheckResult(&rec, res, now)
		if err := e.recordCheckHistory(r, res, now); err != nil {
			return "", "", rec, err
		}
	}
	if rec.Held {
		if rec.Version == "" || rec.URL == "" {
			return "", "", rec, fmt.Errorf("%s: held; upstream %s is outside track %s", r.ID, dash(rec.UpstreamVersion), TrackName(r))
		}
		if rec.UpstreamVersion != "" && rec.UpstreamVersion != rec.Version && !strings.Contains(rec.URL, rec.Version) {
			return "", "", rec, fmt.Errorf("%s: held at %s; upstream %s is outside track %s and the download URL is not version-specific", r.ID, rec.Version, rec.UpstreamVersion, TrackName(r))
		}
	}
	url := r.ResolveDownload(rec.Version, rec.URL)
	if url == "" {
		return "", "", rec, fmt.Errorf("%s: no download URL", r.ID)
	}
	return rec.Version, url, rec, nil
}

func (e *Engine) Build(opts BuildOpts) ([]BuildRow, error) {
	var rows []BuildRow
	var failed int
	err := e.withLock(func() error {
		crateBin, err := build.FindCrateAt(e.Crate)
		if err != nil {
			return err
		}
		lib, err := e.loadLibrary()
		if err != nil {
			return err
		}
		st, err := state.Load(e.Home)
		if err != nil {
			return err
		}
		outDir := opts.OutDir
		if outDir == "" {
			outDir = e.PkgDir()
		}
		ids := filePrefixes(lib)
		var built int
		for _, r := range recipe.ExpandAll(lib) {
			if !r.Matches(opts.ID) {
				continue
			}
			if r.Check.Kind == "" {
				if opts.ID != "" {
					return fmt.Errorf("%s has no version check", r.ID)
				}
				continue
			}
			built++
			start := e.beginProductLog(r.ID, "build")
			row := e.buildOneLocked(crateBin, r, st, outDir, ids, opts, e.productLogWriter(r.ID, "build"))
			rows = append(rows, row)
			e.writeBuildLog(row, false)
			status, errText := "ok", ""
			if row.Error != "" {
				failed++
				status, errText = "error", row.Error
			}
			e.finishProductLog(r.ID, "build", status, errText, start)
		}
		if err := st.Save(e.Home); err != nil {
			return err
		}
		if opts.ID != "" && built == 0 {
			for _, r := range recipe.ExpandAll(lib) {
				if r.Matches(opts.ID) {
					return fmt.Errorf("%s: no check configured", opts.ID)
				}
			}
			return fmt.Errorf("unknown product %q", opts.ID)
		}
		if failed > 0 {
			return fmt.Errorf("%d build(s) failed", failed)
		}
		return nil
	})
	return rows, err
}

// BuildProduct builds one expanded product ID. Download and crate run outside the state lock.
func (e *Engine) BuildProduct(opts BuildOpts) (BuildRow, error) {
	if opts.ID == "" {
		return BuildRow{}, fmt.Errorf("product id is required")
	}
	r, lib, err := e.findExpanded(opts.ID)
	if err != nil {
		return BuildRow{}, err
	}
	if r.Check.Kind == "" {
		return BuildRow{ID: r.ID, Status: "error", Error: r.ID + " has no version check"}, fmt.Errorf("%s has no version check", r.ID)
	}
	crateBin, err := build.FindCrateAt(e.Crate)
	if err != nil {
		return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}, err
	}
	outDir := opts.OutDir
	if outDir == "" {
		outDir = e.PkgDir()
	}
	start := e.beginProductLog(r.ID, "build")
	row := e.buildOne(crateBin, r, lib, outDir, opts, e.productLogWriter(r.ID, "build"))
	e.writeBuildLog(row, true)
	status, errText := "ok", ""
	var ret error
	if row.Error != "" {
		status, errText = "error", row.Error
		ret = fmt.Errorf("%s", row.Error)
	}
	e.finishProductLog(r.ID, "build", status, errText, start)
	return row, ret
}

func (e *Engine) writeBuildLog(row BuildRow, toEngine bool) {
	line := fmt.Sprintf("%s %s %s\n", row.ID, row.Status, row.Pkg)
	if row.Error != "" {
		line = fmt.Sprintf("%s %s %s\n", row.ID, row.Status, row.Error)
	}
	e.appendProductLog(row.ID, "build", line)
	if toEngine && e.Log != nil {
		_, _ = e.log().Write([]byte(line))
	}
}

func (e *Engine) buildOneLocked(crateBin string, r *recipe.Recipe, st *state.File, outDir string, ids []string, opts BuildOpts, log io.Writer) BuildRow {
	rec, _ := st.Get(r.ID)
	version, url, rec, err := e.resolveBuildSource(r, rec, opts.ForceCheck)
	if err != nil {
		rec.BuildError = err.Error()
		st.Put(r.ID, rec)
		return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}
	}
	if !opts.Force && rec.AlreadyBuilt(version, url) {
		updated, err := e.BackfillProduct(r, rec, outDir, ids)
		if err != nil {
			rec.BuildError = err.Error()
			st.Put(r.ID, rec)
			return BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
		}
		rec = updated
		st.Put(r.ID, rec)
		return BuildRow{ID: r.ID, Version: version, Status: "skipped", Pkg: rec.BuiltPath}
	}
	res, err := build.RunLog(crateBin, r, version, url, outDir, log)
	now := time.Now().UTC()
	if err != nil {
		rec.BuildError = err.Error()
		st.Put(r.ID, rec)
		return BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
	}
	rec.Version = version
	rec.URL = url
	rec.BuiltVersion = res.Version
	rec.BuiltURL = res.URL
	rec.BuiltPath = res.Path
	rec.BuiltAt = now
	rec.BuildError = ""
	if err := e.captureBuild(r, version, url, res.Path, now); err != nil {
		rec.BuildError = err.Error()
		st.Put(r.ID, rec)
		return BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
	}
	if _, err := e.pruneProduct(r, outDir, ids); err != nil {
		rec.BuildError = err.Error()
		st.Put(r.ID, rec)
		return BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
	}
	st.Put(r.ID, rec)
	return BuildRow{ID: r.ID, Version: version, Status: "built", Pkg: res.Path}
}

func (e *Engine) buildOne(crateBin string, r *recipe.Recipe, lib []*recipe.Recipe, outDir string, opts BuildOpts, log io.Writer) BuildRow {
	ids := filePrefixes(lib)
	var rec state.Record
	if err := e.withLock(func() error {
		st, err := state.Load(e.Home)
		if err != nil {
			return err
		}
		rec, _ = st.Get(r.ID)
		return nil
	}); err != nil {
		return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}
	}

	needCheck := opts.ForceCheck || rec.Version == "" || rec.URL == ""
	if needCheck {
		res, err := check.RunAt(e.client(), r, track.Current(r, rec.Version))
		now := time.Now().UTC()
		if err != nil {
			_ = e.withLock(func() error {
				st, loadErr := state.Load(e.Home)
				if loadErr != nil {
					return loadErr
				}
				cur, _ := st.Get(r.ID)
				cur.CheckedAt = now
				cur.Error = err.Error()
				cur.BuildError = err.Error()
				st.Put(r.ID, cur)
				return st.Save(e.Home)
			})
			return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}
		}
		if err := e.withLock(func() error {
			st, loadErr := state.Load(e.Home)
			if loadErr != nil {
				return loadErr
			}
			cur, _ := st.Get(r.ID)
			ApplyCheckResult(&cur, res, now)
			if err := e.recordCheckHistory(r, res, now); err != nil {
				return err
			}
			st.Put(r.ID, cur)
			rec = cur
			return st.Save(e.Home)
		}); err != nil {
			return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}
		}
	}

	version, url, rec, err := e.resolveBuildSource(r, rec, false)
	if err != nil {
		_ = e.withLock(func() error {
			st, loadErr := state.Load(e.Home)
			if loadErr != nil {
				return loadErr
			}
			cur, _ := st.Get(r.ID)
			cur.BuildError = err.Error()
			st.Put(r.ID, cur)
			return st.Save(e.Home)
		})
		return BuildRow{ID: r.ID, Status: "error", Error: err.Error()}
	}

	if !opts.Force && rec.AlreadyBuilt(version, url) {
		var row BuildRow
		_ = e.withLock(func() error {
			st, loadErr := state.Load(e.Home)
			if loadErr != nil {
				row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: loadErr.Error()}
				return loadErr
			}
			cur, _ := st.Get(r.ID)
			updated, err := e.BackfillProduct(r, cur, outDir, ids)
			if err != nil {
				cur.BuildError = err.Error()
				st.Put(r.ID, cur)
				_ = st.Save(e.Home)
				row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
				return err
			}
			st.Put(r.ID, updated)
			if err := st.Save(e.Home); err != nil {
				row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
				return err
			}
			row = BuildRow{ID: r.ID, Version: version, Status: "skipped", Pkg: updated.BuiltPath}
			return nil
		})
		return row
	}

	res, err := build.RunLog(crateBin, r, version, url, outDir, log)
	now := time.Now().UTC()
	if err != nil {
		_ = e.withLock(func() error {
			st, loadErr := state.Load(e.Home)
			if loadErr != nil {
				return loadErr
			}
			cur, _ := st.Get(r.ID)
			cur.BuildError = err.Error()
			st.Put(r.ID, cur)
			return st.Save(e.Home)
		})
		return BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
	}

	var row BuildRow
	_ = e.withLock(func() error {
		st, loadErr := state.Load(e.Home)
		if loadErr != nil {
			row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: loadErr.Error()}
			return loadErr
		}
		cur, _ := st.Get(r.ID)
		cur.Version = version
		cur.URL = url
		cur.BuiltVersion = res.Version
		cur.BuiltURL = res.URL
		cur.BuiltPath = res.Path
		cur.BuiltAt = now
		cur.BuildError = ""
		if err := e.captureBuild(r, version, url, res.Path, now); err != nil {
			cur.BuildError = err.Error()
			st.Put(r.ID, cur)
			_ = st.Save(e.Home)
			row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
			return err
		}
		if _, err := e.pruneProduct(r, outDir, ids); err != nil {
			cur.BuildError = err.Error()
			st.Put(r.ID, cur)
			_ = st.Save(e.Home)
			row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
			return err
		}
		st.Put(r.ID, cur)
		if err := st.Save(e.Home); err != nil {
			row = BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()}
			return err
		}
		row = BuildRow{ID: r.ID, Version: version, Status: "built", Pkg: res.Path}
		return nil
	})
	return row
}
