package hints

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	SourceHomebrew      = "homebrew"
	SourceInstallomator = "installomator"
	SourceAutoPkg       = "autopkg"
)

// Item is one product hint from a community catalog.
type Item struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Version   string `json:"version,omitempty"`
	URL       string `json:"url,omitempty"`
	Homepage  string `json:"homepage,omitempty"`
	TeamID    string `json:"team_id,omitempty"`
	Type      string `json:"type,omitempty"`
	CheckKind string `json:"check_kind,omitempty"`
	CheckURL  string `json:"check_url,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Computed  bool   `json:"computed,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

// Index is one imported catalog snapshot.
type Index struct {
	Source    string          `json:"source"`
	FetchedAt time.Time       `json:"fetched_at"`
	Items     map[string]Item `json:"items"`
}

func Dir(home string) string {
	return filepath.Join(home, "hints")
}

func Path(home, source string) string {
	return filepath.Join(Dir(home), source+".json")
}

func Load(home, source string) (*Index, error) {
	data, err := os.ReadFile(Path(home, source))
	if err != nil {
		if os.IsNotExist(err) {
			return &Index{Source: source, Items: map[string]Item{}}, nil
		}
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, err
	}
	if idx.Items == nil {
		idx.Items = map[string]Item{}
	}
	return &idx, nil
}

func LoadAll(home string) (map[string]*Index, error) {
	out := map[string]*Index{}
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx, err := Load(home, source)
		if err != nil {
			return nil, err
		}
		out[source] = idx
	}
	return out, nil
}

func (idx *Index) Save(home string) error {
	if err := os.MkdirAll(Dir(home), 0o755); err != nil {
		return err
	}
	if idx.Items == nil {
		idx.Items = map[string]Item{}
	}
	if idx.FetchedAt.IsZero() {
		idx.FetchedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := Path(home, idx.Source) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(home, idx.Source))
}

func (idx *Index) Sorted() []Item {
	out := make([]Item, 0, len(idx.Items))
	for _, item := range idx.Items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (idx *Index) Get(id string) (Item, bool) {
	item, ok := idx.Items[id]
	return item, ok
}
