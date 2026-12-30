package ops

import (
	"io"
	"os"
	"path/filepath"

	"punnet/internal/artifact"
	"punnet/internal/fetch"
	"punnet/internal/homelock"
	"punnet/internal/recipe"
)

// Engine runs library operations against one home and library tree.
type Engine struct {
	Library string
	Home    string
	Client  *fetch.Client
	Crate   string
	Log     io.Writer
}

func New(library, home string) *Engine {
	return &Engine{
		Library: library,
		Home:    home,
		Client:  fetch.New(),
		Log:     os.Stdout,
	}
}

func (e *Engine) PkgDir() string {
	return filepath.Join(e.Home, "pkgs")
}

func (e *Engine) client() *fetch.Client {
	if e.Client != nil {
		return e.Client
	}
	return fetch.New()
}

func (e *Engine) log() io.Writer {
	if e.Log != nil {
		return e.Log
	}
	return io.Discard
}

func (e *Engine) withLock(fn func() error) error {
	return homelock.With(e.Home, fn)
}

func (e *Engine) loadLibrary() ([]*recipe.Recipe, error) {
	return recipe.LoadLibrary(e.Library)
}

func filePrefixes(lib []*recipe.Recipe) []string {
	return artifact.FilePrefixes(lib)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
