package hints

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"punnet/internal/fetch"
)

const DefaultHomebrewURL = "https://formulae.brew.sh/api/cask.json"

type homebrewCask struct {
	Token    string   `json:"token"`
	Name     []string `json:"name"`
	Homepage string   `json:"homepage"`
	URL      string   `json:"url"`
	Version  string   `json:"version"`
}

// ImportHomebrew reads the Homebrew cask API JSON from a URL or local file.
func ImportHomebrew(client *fetch.Client, from string) (*Index, error) {
	if from == "" {
		from = envOr("PUNNET_HOMEBREW_URL", DefaultHomebrewURL)
	}
	data, err := readSource(client, from)
	if err != nil {
		return nil, err
	}
	return ParseHomebrew(data)
}

func ParseHomebrew(data []byte) (*Index, error) {
	var casks []homebrewCask
	if err := json.Unmarshal(data, &casks); err != nil {
		// A single cask object is also accepted for fixtures.
		var one homebrewCask
		if err2 := json.Unmarshal(data, &one); err2 != nil {
			return nil, fmt.Errorf("homebrew json: %w", err)
		}
		casks = []homebrewCask{one}
	}
	idx := &Index{
		Source:    SourceHomebrew,
		FetchedAt: time.Now().UTC(),
		Items:     map[string]Item{},
	}
	for _, c := range casks {
		if c.Token == "" {
			continue
		}
		name := c.Token
		if len(c.Name) > 0 && c.Name[0] != "" {
			name = c.Name[0]
		}
		idx.Items[c.Token] = Item{
			Source:   SourceHomebrew,
			ID:       c.Token,
			Name:     name,
			Version:  c.Version,
			URL:      c.URL,
			Homepage: c.Homepage,
		}
	}
	return idx, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
