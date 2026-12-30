package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/build"
	"punnet/internal/check"
	"punnet/internal/history"
	"punnet/internal/inspect"
	"punnet/internal/recipe"
	"punnet/internal/retain"
	"punnet/internal/state"
)

func (e *Engine) recordCheckHistory(r *recipe.Recipe, res check.Result, now time.Time) error {
	hist, err := history.Load(e.Home, r.ID)
	if err != nil {
		return err
	}
	if res.Version != "" {
		hist.Seen(res.Version, res.URL, res.UpstreamVersion, res.Held, res.PublishedAt, now)
	}
	if res.UpstreamVersion != "" && res.UpstreamVersion != res.Version {
		hist.Seen(res.UpstreamVersion, res.UpstreamURL, res.UpstreamVersion, false, time.Time{}, now)
	}
	return hist.Save(e.Home)
}

func (e *Engine) captureBuild(r *recipe.Recipe, version, url, pkgPath string, builtAt time.Time) error {
	got, err := inspect.Run(pkgPath)
	if err != nil {
		return err
	}
	man := &artifact.Manifest{
		ID:      r.ID,
		Version: version,
		URL:     url,
		Pkg:     pkgPath,
		BuiltAt: builtAt.UTC(),
		Origin:  artifact.Origin(r),
		SHA256:  got.SHA256,
		Size:    got.Size,
		Inspect: got.Inspect,
	}
	if err := man.Save(); err != nil {
		return err
	}
	hist, err := history.Load(e.Home, r.ID)
	if err != nil {
		return err
	}
	hist.RecordBuild(version, history.Build{
		BuiltAt: builtAt.UTC(),
		Path:    pkgPath,
		Origin:  man.Origin,
		SHA256:  man.SHA256,
		Size:    man.Size,
		Inspect: man.Inspect,
	})
	return hist.Save(e.Home)
}

func recipePrefixes(r *recipe.Recipe) []string {
	out := []string{r.ID}
	if r.BundleID != "" && r.BundleID != r.ID {
		out = append(out, r.BundleID)
	}
	return out
}

func (e *Engine) alignPkg(r *recipe.Recipe, pkgPath string, hist *history.File) (string, error) {
	_, version, ok := artifact.ParseName(filepath.Base(pkgPath), recipePrefixes(r))
	if !ok {
		return pkgPath, nil
	}
	want := filepath.Join(filepath.Dir(pkgPath), build.OutputName(r, version))
	if pkgPath == want {
		return pkgPath, nil
	}
	if _, err := os.Stat(want); err == nil {
		return "", fmt.Errorf("%s already exists", want)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(pkgPath, want); err != nil {
		return "", err
	}
	oldSide := artifact.SidecarPath(pkgPath)
	newSide := artifact.SidecarPath(want)
	if _, err := os.Stat(oldSide); err == nil {
		if err := os.Rename(oldSide, newSide); err != nil {
			return "", err
		}
		if man, err := artifact.Load(want); err == nil {
			man.Pkg = want
			if err := man.Save(); err != nil {
				return "", err
			}
		}
	}
	if hist != nil {
		hist.ReplacePath(pkgPath, want)
	}
	return want, nil
}

func (e *Engine) inspectPkg(r *recipe.Recipe, pkgPath string) error {
	_, version, ok := artifact.ParseName(filepath.Base(pkgPath), recipePrefixes(r))
	if !ok {
		return fmt.Errorf("%s: cannot parse pkg name", pkgPath)
	}
	man, err := artifact.Ensure(r, version, "", pkgPath, time.Time{})
	if err != nil {
		return err
	}
	got, err := inspect.Run(pkgPath)
	if err != nil {
		return err
	}
	man.SHA256 = got.SHA256
	man.Size = got.Size
	man.Inspect = got.Inspect
	if man.Origin == "" {
		man.Origin = artifact.Origin(r)
	}
	if err := man.Save(); err != nil {
		return err
	}
	hist, err := history.Load(e.Home, r.ID)
	if err != nil {
		return err
	}
	hist.RecordBuild(version, history.Build{
		BuiltAt: man.BuiltAt,
		Path:    pkgPath,
		Origin:  man.Origin,
		SHA256:  man.SHA256,
		Size:    man.Size,
		Inspect: man.Inspect,
	})
	hist.RecordInspect(version, pkgPath, man.Inspect)
	return hist.Save(e.Home)
}

func (e *Engine) BackfillProduct(r *recipe.Recipe, rec state.Record, pkgDir string, stems []string) (state.Record, error) {
	hist, err := history.Load(e.Home, r.ID)
	if err != nil {
		return rec, err
	}
	if rec.Version != "" {
		seen := rec.CheckedAt
		if seen.IsZero() {
			seen = time.Now().UTC()
		}
		hist.Seen(rec.Version, rec.URL, rec.UpstreamVersion, rec.Held, time.Time{}, seen)
	}
	if rec.UpstreamVersion != "" && rec.UpstreamVersion != rec.Version {
		seen := rec.CheckedAt
		if seen.IsZero() {
			seen = time.Now().UTC()
		}
		hist.Seen(rec.UpstreamVersion, rec.UpstreamURL, rec.UpstreamVersion, false, time.Time{}, seen)
	}
	paths, err := artifact.List(pkgDir, r, stems)
	if err != nil {
		return rec, err
	}
	for _, path := range paths {
		aligned, err := e.alignPkg(r, path, hist)
		if err != nil {
			return rec, err
		}
		if rec.BuiltPath == path {
			rec.BuiltPath = aligned
		}
		path = aligned
		_, version, ok := artifact.ParseName(filepath.Base(path), stems)
		if !ok {
			continue
		}
		url := ""
		builtAt := time.Time{}
		if rec.BuiltVersion == version {
			url = rec.BuiltURL
			builtAt = rec.BuiltAt
		}
		man, err := artifact.Ensure(r, version, url, path, builtAt)
		if err != nil {
			return rec, err
		}
		if man.Inspect.Status == "" {
			got, err := inspect.Run(path)
			if err != nil {
				return rec, err
			}
			man.SHA256 = got.SHA256
			man.Size = got.Size
			man.Inspect = got.Inspect
			if err := man.Save(); err != nil {
				return rec, err
			}
		}
		hist.RecordBuild(version, history.Build{
			BuiltAt: man.BuiltAt,
			Path:    path,
			Origin:  man.Origin,
			SHA256:  man.SHA256,
			Size:    man.Size,
			Inspect: man.Inspect,
		})
	}
	if rec.BuiltVersion != "" && rec.BuiltPath != "" {
		if _, err := os.Stat(rec.BuiltPath); err == nil {
			aligned, err := e.alignPkg(r, rec.BuiltPath, hist)
			if err != nil {
				return rec, err
			}
			rec.BuiltPath = aligned
			if _, err := artifact.Ensure(r, rec.BuiltVersion, rec.BuiltURL, rec.BuiltPath, rec.BuiltAt); err != nil {
				return rec, err
			}
		}
	}
	if err := hist.Save(e.Home); err != nil {
		return rec, err
	}
	return rec, nil
}

func (e *Engine) BackfillLibrary(lib []*recipe.Recipe, pkgDir string) error {
	st, err := state.Load(e.Home)
	if err != nil {
		return err
	}
	stems := filePrefixes(lib)
	changed := false
	for _, r := range recipe.ExpandAll(lib) {
		rec, _ := st.Get(r.ID)
		updated, err := e.BackfillProduct(r, rec, pkgDir, stems)
		if err != nil {
			return err
		}
		if updated.BuiltPath != rec.BuiltPath {
			st.Put(r.ID, updated)
			changed = true
		}
	}
	if changed {
		return st.Save(e.Home)
	}
	return nil
}

func (e *Engine) pruneProduct(r *recipe.Recipe, pkgDir string, ids []string) ([]string, error) {
	return retain.Prune(e.Home, pkgDir, r, ids, time.Now().UTC())
}

// HistoryRow is one observed version for CLI and API output.
type HistoryRow struct {
	ID        string          `json:"id"`
	Version   string          `json:"version"`
	FirstSeen time.Time       `json:"first_seen_at"`
	Published time.Time       `json:"published_at,omitzero"`
	Origin    string          `json:"origin,omitempty"`
	Signed    string          `json:"signed,omitempty"`
	Local     bool            `json:"local"`
	URL       string          `json:"url,omitempty"`
	History   history.Version `json:"history"`
}

func SignedLabel(insp history.Inspect) string {
	if insp.Signed != nil {
		if *insp.Signed {
			return "yes"
		}
		return "no"
	}
	if insp.Status != "" {
		return insp.Status
	}
	return "-"
}

func (e *Engine) History(id string) ([]HistoryRow, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		return nil, err
	}
	if err := e.withLock(func() error {
		return e.BackfillLibrary(lib, e.PkgDir())
	}); err != nil {
		return nil, err
	}
	var out []HistoryRow
	var matched int
	for _, r := range recipe.ExpandAll(lib) {
		if !r.Matches(id) {
			continue
		}
		matched++
		hist, err := history.Load(e.Home, r.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range hist.LatestFirst() {
			origin, signed, local := "-", "-", false
			if b, ok := v.CurrentBuild(); ok {
				origin = dash(b.Origin)
				signed = SignedLabel(b.Inspect)
				if b.Path != "" {
					if _, err := os.Stat(b.Path); err == nil {
						local = true
					}
				}
			} else if len(v.Builds) > 0 {
				b := v.Builds[len(v.Builds)-1]
				origin = dash(b.Origin)
				signed = SignedLabel(b.Inspect)
			}
			out = append(out, HistoryRow{
				ID:        r.ID,
				Version:   v.Version,
				FirstSeen: v.FirstSeenAt,
				Published: v.PublishedAt,
				Origin:    origin,
				Signed:    signed,
				Local:     local,
				URL:       v.URL,
				History:   v,
			})
		}
	}
	if id != "" && matched == 0 {
		return nil, fmt.Errorf("unknown product %q", id)
	}
	return out, nil
}

// InspectRow is one local PKG inspect result.
type InspectRow struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Origin  string `json:"origin,omitempty"`
	Signed  string `json:"signed,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Path    string `json:"path"`
}

func (e *Engine) Inspect(id string) ([]InspectRow, error) {
	var out []InspectRow
	err := e.withLock(func() error {
		lib, err := e.loadLibrary()
		if err != nil {
			return err
		}
		pkgDir := e.PkgDir()
		if err := e.BackfillLibrary(lib, pkgDir); err != nil {
			return err
		}
		stems := filePrefixes(lib)
		var matched int
		for _, r := range recipe.ExpandAll(lib) {
			if !r.Matches(id) {
				continue
			}
			matched++
			start := e.beginProductLog(r.ID, "inspect")
			rows, err := e.inspectRecipeLocked(r, pkgDir, stems)
			if err != nil {
				e.finishProductLog(r.ID, "inspect", "error", err.Error(), start)
				return err
			}
			for _, row := range rows {
				e.appendProductLog(r.ID, "inspect", fmt.Sprintf("%s %s %s\n", row.ID, row.Version, row.SHA256))
			}
			e.finishProductLog(r.ID, "inspect", "ok", "", start)
			out = append(out, rows...)
		}
		if id != "" && matched == 0 {
			return fmt.Errorf("unknown product %q", id)
		}
		return nil
	})
	return out, err
}

// InspectProduct inspects local PKGs for one expanded product ID.
func (e *Engine) InspectProduct(id string) ([]InspectRow, error) {
	r, lib, err := e.findExpanded(id)
	if err != nil {
		return nil, err
	}
	start := e.beginProductLog(r.ID, "inspect")
	var rows []InspectRow
	err = e.withLock(func() error {
		pkgDir := e.PkgDir()
		st, loadErr := state.Load(e.Home)
		if loadErr != nil {
			return loadErr
		}
		rec, _ := st.Get(r.ID)
		if _, backfillErr := e.BackfillProduct(r, rec, pkgDir, filePrefixes(lib)); backfillErr != nil {
			return backfillErr
		}
		var inspectErr error
		rows, inspectErr = e.inspectRecipeLocked(r, pkgDir, filePrefixes(lib))
		return inspectErr
	})
	if err != nil {
		e.appendProductLog(r.ID, "inspect", err.Error()+"\n")
		e.finishProductLog(r.ID, "inspect", "error", err.Error(), start)
		return rows, err
	}
	for _, row := range rows {
		line := fmt.Sprintf("%s %s %s\n", row.ID, row.Version, row.SHA256)
		e.appendProductLog(r.ID, "inspect", line)
		if e.Log != nil {
			_, _ = e.log().Write([]byte(line))
		}
	}
	e.finishProductLog(r.ID, "inspect", "ok", "", start)
	return rows, nil
}

func (e *Engine) inspectRecipeLocked(r *recipe.Recipe, pkgDir string, stems []string) ([]InspectRow, error) {
	paths, err := artifact.List(pkgDir, r, stems)
	if err != nil {
		return nil, err
	}
	var out []InspectRow
	for _, path := range paths {
		if err := e.inspectPkg(r, path); err != nil {
			return out, err
		}
		man, err := artifact.Load(path)
		if err != nil {
			return out, err
		}
		out = append(out, InspectRow{
			ID:      r.ID,
			Version: man.Version,
			Origin:  man.Origin,
			Signed:  SignedLabel(man.Inspect),
			SHA256:  man.SHA256,
			Path:    path,
		})
	}
	return out, nil
}

// PruneRow is retention applied to one product.
type PruneRow struct {
	ID      string   `json:"id"`
	Keep    int      `json:"keep"`
	Removed []string `json:"removed,omitempty"`
}

func (e *Engine) Prune(id string) ([]PruneRow, error) {
	var out []PruneRow
	err := e.withLock(func() error {
		lib, err := e.loadLibrary()
		if err != nil {
			return err
		}
		pkgDir := e.PkgDir()
		if err := e.BackfillLibrary(lib, pkgDir); err != nil {
			return err
		}
		stems := filePrefixes(lib)
		var matched int
		for _, r := range recipe.ExpandAll(lib) {
			if !r.Matches(id) {
				continue
			}
			matched++
			start := e.beginProductLog(r.ID, "prune")
			removed, err := e.pruneProduct(r, pkgDir, stems)
			if err != nil {
				e.finishProductLog(r.ID, "prune", "error", err.Error(), start)
				return err
			}
			row := PruneRow{ID: r.ID, Keep: retain.Keep(r), Removed: removed}
			e.appendProductLog(r.ID, "prune", fmt.Sprintf("%s keep %d removed %d\n", row.ID, row.Keep, len(row.Removed)))
			e.finishProductLog(r.ID, "prune", "ok", "", start)
			out = append(out, row)
		}
		if id != "" && matched == 0 {
			return fmt.Errorf("unknown product %q", id)
		}
		return nil
	})
	return out, err
}

// PruneProduct applies retention for one expanded product ID.
func (e *Engine) PruneProduct(id string) (PruneRow, error) {
	r, lib, err := e.findExpanded(id)
	if err != nil {
		return PruneRow{}, err
	}
	start := e.beginProductLog(r.ID, "prune")
	var row PruneRow
	err = e.withLock(func() error {
		pkgDir := e.PkgDir()
		st, loadErr := state.Load(e.Home)
		if loadErr != nil {
			return loadErr
		}
		rec, _ := st.Get(r.ID)
		if _, backfillErr := e.BackfillProduct(r, rec, pkgDir, filePrefixes(lib)); backfillErr != nil {
			return backfillErr
		}
		removed, pruneErr := e.pruneProduct(r, pkgDir, filePrefixes(lib))
		if pruneErr != nil {
			return pruneErr
		}
		row = PruneRow{ID: r.ID, Keep: retain.Keep(r), Removed: removed}
		return nil
	})
	if err != nil {
		e.appendProductLog(r.ID, "prune", err.Error()+"\n")
		e.finishProductLog(r.ID, "prune", "error", err.Error(), start)
		return row, err
	}
	line := fmt.Sprintf("%s keep %d removed %d\n", row.ID, row.Keep, len(row.Removed))
	e.appendProductLog(r.ID, "prune", line)
	if e.Log != nil {
		_, _ = e.log().Write([]byte(line))
	}
	e.finishProductLog(r.ID, "prune", "ok", "", start)
	return row, nil
}
