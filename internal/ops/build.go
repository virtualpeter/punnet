package ops

import (
	"fmt"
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
			rec, _ := st.Get(r.ID)
			version, url, rec, err := e.resolveBuildSource(r, rec, opts.ForceCheck)
			if err != nil {
				failed++
				rec.BuildError = err.Error()
				st.Put(r.ID, rec)
				rows = append(rows, BuildRow{ID: r.ID, Status: "error", Error: err.Error()})
				continue
			}
			if !opts.Force && rec.AlreadyBuilt(version, url) {
				updated, err := e.BackfillProduct(r, rec, outDir, ids)
				if err != nil {
					return err
				}
				rec = updated
				st.Put(r.ID, rec)
				rows = append(rows, BuildRow{ID: r.ID, Version: version, Status: "skipped", Pkg: rec.BuiltPath})
				continue
			}
			res, err := build.RunLog(crateBin, r, version, url, outDir, e.log())
			now := time.Now().UTC()
			if err != nil {
				failed++
				rec.BuildError = err.Error()
				st.Put(r.ID, rec)
				rows = append(rows, BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()})
				continue
			}
			rec.Version = version
			rec.URL = url
			rec.BuiltVersion = res.Version
			rec.BuiltURL = res.URL
			rec.BuiltPath = res.Path
			rec.BuiltAt = now
			rec.BuildError = ""
			if err := e.captureBuild(r, version, url, res.Path, now); err != nil {
				failed++
				rec.BuildError = err.Error()
				st.Put(r.ID, rec)
				rows = append(rows, BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()})
				continue
			}
			if _, err := e.pruneProduct(r, outDir, ids); err != nil {
				failed++
				rec.BuildError = err.Error()
				st.Put(r.ID, rec)
				rows = append(rows, BuildRow{ID: r.ID, Version: version, Status: "error", Error: err.Error()})
				continue
			}
			st.Put(r.ID, rec)
			rows = append(rows, BuildRow{ID: r.ID, Version: version, Status: "built", Pkg: res.Path})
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
