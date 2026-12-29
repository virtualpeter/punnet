package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/check"
	"punnet/internal/history"
	"punnet/internal/inspect"
	"punnet/internal/recipe"
	"punnet/internal/retain"
	"punnet/internal/state"
)

func defaultPkgDir(cfg config) string {
	return filepath.Join(cfg.home, "pkgs")
}

func productIDs(lib []*recipe.Recipe) []string {
	var ids []string
	for _, r := range recipe.ExpandAll(lib) {
		ids = append(ids, r.ID)
	}
	return ids
}

func recordCheckHistory(home string, r *recipe.Recipe, res check.Result, now time.Time) error {
	hist, err := history.Load(home, r.ID)
	if err != nil {
		return err
	}
	if res.Version != "" {
		hist.Seen(res.Version, res.URL, res.UpstreamVersion, res.Held, res.PublishedAt, now)
	}
	if res.UpstreamVersion != "" && res.UpstreamVersion != res.Version {
		hist.Seen(res.UpstreamVersion, res.UpstreamURL, res.UpstreamVersion, false, time.Time{}, now)
	}
	return hist.Save(home)
}

func captureBuild(home string, r *recipe.Recipe, version, url, pkgPath string, builtAt time.Time) error {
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
	hist, err := history.Load(home, r.ID)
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
	return hist.Save(home)
}

func inspectPkg(home string, r *recipe.Recipe, pkgPath string) error {
	_, version, ok := artifact.ParseName(filepath.Base(pkgPath), []string{r.ID})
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
	hist, err := history.Load(home, r.ID)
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
	return hist.Save(home)
}

func backfillProduct(cfg config, r *recipe.Recipe, rec state.Record, pkgDir string, ids []string) error {
	hist, err := history.Load(cfg.home, r.ID)
	if err != nil {
		return err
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
	paths, err := artifact.List(pkgDir, r.ID, ids)
	if err != nil {
		return err
	}
	for _, path := range paths {
		_, version, ok := artifact.ParseName(filepath.Base(path), ids)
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
			return err
		}
		if man.Inspect.Status == "" {
			got, err := inspect.Run(path)
			if err != nil {
				return err
			}
			man.SHA256 = got.SHA256
			man.Size = got.Size
			man.Inspect = got.Inspect
			if err := man.Save(); err != nil {
				return err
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
			if _, err := artifact.Ensure(r, rec.BuiltVersion, rec.BuiltURL, rec.BuiltPath, rec.BuiltAt); err != nil {
				return err
			}
		}
	}
	return hist.Save(cfg.home)
}

func backfillLibrary(cfg config, lib []*recipe.Recipe, pkgDir string) error {
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	ids := productIDs(lib)
	for _, r := range recipe.ExpandAll(lib) {
		rec, _ := st.Get(r.ID)
		if err := backfillProduct(cfg, r, rec, pkgDir, ids); err != nil {
			return err
		}
	}
	return nil
}

func pruneProduct(cfg config, r *recipe.Recipe, pkgDir string, ids []string) ([]string, error) {
	return retain.Prune(cfg.home, pkgDir, r, ids, time.Now().UTC())
}
