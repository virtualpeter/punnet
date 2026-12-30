package cli

import (
	"path/filepath"

	"punnet/internal/ops"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

func defaultPkgDir(cfg config) string {
	return filepath.Join(cfg.home, "pkgs")
}

func (cfg config) engine() *ops.Engine {
	e := ops.New(cfg.library, cfg.home)
	e.Client = cfg.client
	e.Crate = cfg.crate
	return e
}

func backfillProduct(cfg config, r *recipe.Recipe, rec state.Record, pkgDir string, ids []string) (state.Record, error) {
	return cfg.engine().BackfillProduct(r, rec, pkgDir, ids)
}
