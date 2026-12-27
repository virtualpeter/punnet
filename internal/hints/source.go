package hints

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"punnet/internal/fetch"
)

func readSource(client *fetch.Client, from string) ([]byte, error) {
	if from == "" {
		return nil, fmt.Errorf("empty source")
	}
	if strings.HasPrefix(from, "http://") || strings.HasPrefix(from, "https://") {
		body, _, err := client.Get(from)
		return body, err
	}
	path := from
	if strings.HasPrefix(from, "file://") {
		u, err := url.Parse(from)
		if err != nil {
			return nil, err
		}
		path = u.Path
	}
	return os.ReadFile(path)
}

func isHTTP(from string) bool {
	return strings.HasPrefix(from, "http://") || strings.HasPrefix(from, "https://")
}

func walkTarGz(r io.Reader, fn func(name string, body []byte) error) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(tr, 2<<20))
		if err != nil {
			return err
		}
		if err := fn(hdr.Name, body); err != nil {
			return err
		}
	}
}

func walkDir(root string, fn func(name string, body []byte) error) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		return fn(rel, body)
	})
}
