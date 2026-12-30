package ops

import (
	"fmt"
	"io"
	"time"

	"punnet/internal/productlog"
	"punnet/internal/recipe"
)

func (e *Engine) jobProducts(id string) ([]*recipe.Recipe, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		return nil, err
	}
	var out []*recipe.Recipe
	for _, r := range recipe.ExpandAll(lib) {
		if r.Matches(id) {
			out = append(out, r)
		}
	}
	if id != "" && len(out) == 0 {
		return nil, fmt.Errorf("unknown product %q", id)
	}
	return out, nil
}

// JobProducts lists expanded recipes a check/build/inspect/prune should run.
func (e *Engine) JobProducts(id string) ([]*recipe.Recipe, error) {
	return e.jobProducts(id)
}

func (e *Engine) findExpanded(id string) (*recipe.Recipe, []*recipe.Recipe, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range recipe.ExpandAll(lib) {
		if r.ID == id {
			return r, lib, nil
		}
	}
	return nil, lib, fmt.Errorf("unknown product %q", id)
}

func (e *Engine) beginProductLog(id, kind string) time.Time {
	start := time.Now().UTC()
	_ = productlog.Start(e.Home, id, "", kind, start)
	return start
}

func (e *Engine) appendProductLog(id, kind, text string) {
	_ = productlog.Append(e.Home, id, "", kind, text)
}

func (e *Engine) finishProductLog(id, kind, status, errText string, _ time.Time) {
	_ = productlog.Finish(e.Home, id, "", kind, status, errText, "", time.Now().UTC())
}

type teeWriter struct {
	a io.Writer
	b func(string)
}

func (w teeWriter) Write(p []byte) (int, error) {
	if w.a != nil {
		if _, err := w.a.Write(p); err != nil {
			return 0, err
		}
	}
	if w.b != nil {
		w.b(string(p))
	}
	return len(p), nil
}

func (e *Engine) productLogWriter(id, kind string) io.Writer {
	return teeWriter{
		a: e.log(),
		b: func(s string) { e.appendProductLog(id, kind, s) },
	}
}
