package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"punnet/internal/paths"
)

const (
	// ManagedPrefsDomain is the macOS preference domain that forces punnet config.
	ManagedPrefsDomain = "virtualpete.punnet.cli"
	// EnvManagedPlist, when set, is the only managed plist loaded.
	EnvManagedPlist = "PUNNET_MANAGED_PLIST"
)

// Options selects config files and command-line overrides.
type Options struct {
	ConfigFile  string
	ConfigDir   string
	Library     string
	Home        string
	Crate       string
	GitHubToken string
	Runtime     bool
}

// Config is the punnet configuration.
type Config struct {
	ConfigFile  string   `yaml:"config_file" json:"config_file"`
	ConfigDir   string   `yaml:"config_dir" json:"config_dir"`
	Server      Server   `yaml:"server" json:"server"`
	TLS         TLS      `yaml:"tls" json:"tls"`
	Library     string   `yaml:"library" json:"library"`
	Home        string   `yaml:"home" json:"home"`
	Crate       string   `yaml:"crate" json:"crate"`
	GitHubToken string   `yaml:"github_token" json:"github_token,omitempty"`
	Auth        Auth     `yaml:"auth" json:"auth"`
	Schedule    Schedule `yaml:"schedule" json:"schedule"`

	managed bool `yaml:"-" json:"-"`
}

type Server struct {
	ListenAddr               string `yaml:"listen_addr" json:"listen_addr"`
	PublicURL                string `yaml:"public_url" json:"public_url"`
	InsecureAllowWithoutAuth bool   `yaml:"insecure_allow_without_auth" json:"insecure_allow_without_auth"`
}

type TLS struct {
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	CertFile string `yaml:"cert_file" json:"cert_file"`
	KeyFile  string `yaml:"key_file" json:"key_file"`
}

type Auth struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	SigningKey string `yaml:"signing_key" json:"signing_key,omitempty"`
	TokenTTL   string `yaml:"token_ttl" json:"token_ttl"`
}

type Schedule struct {
	CheckInterval string `yaml:"check_interval" json:"check_interval"`
	AutoBuild     bool   `yaml:"auto_build" json:"auto_build"`
}

func Defaults() Config {
	d := paths.For("")
	return Config{
		ConfigFile: d.ConfigFile,
		ConfigDir:  d.ConfigDir,
		Server: Server{
			ListenAddr: "127.0.0.1:8080",
		},
		Library: d.Library,
		Home:    d.Home,
		Crate:   d.Crate,
		Auth: Auth{
			Enabled:  true,
			TokenTTL: "12h",
		},
		Schedule: Schedule{
			CheckInterval: "6h",
			AutoBuild:     true,
		},
	}
}

// Load reads OS defaults, config files, config.d, environment, optional
// runtime JSON, managed preferences, then command-line overrides.
func Load(opts Options) (Config, error) {
	if err := requireConfigFile(opts); err != nil {
		return Config{}, err
	}
	merged := configMap(Defaults())
	files, dirs, primary, primaryDir := discover(opts)
	for _, path := range files {
		if err := overlayYAMLFile(merged, path); err != nil {
			return Config{}, err
		}
	}
	if cfgDir := stringValue(merged["config_dir"]); cfgDir != "" && opts.ConfigDir == "" && os.Getenv("PUNNET_CONFIG_DIR") == "" {
		dirs = appendUnique(dirs, cfgDir)
		primaryDir = cfgDir
	}
	for _, dir := range dirs {
		if err := overlayConfigDir(merged, dir); err != nil {
			return Config{}, err
		}
	}
	overlayEnv(merged)
	cfg, err := decodeMap(merged)
	if err != nil {
		return Config{}, err
	}
	cfg.applyDefaults()
	if opts.Runtime && cfg.Home != "" {
		runtime, err := LoadRuntime(cfg.Home, cfg)
		if err != nil {
			return Config{}, err
		}
		cfg = runtime
	}
	cfg, err = ApplyManaged(cfg)
	if err != nil {
		return Config{}, err
	}
	cfg.applyCLI(opts)
	cfg.applyDefaults()
	if cfg.ConfigFile == "" {
		cfg.ConfigFile = primary
	}
	if cfg.ConfigDir == "" {
		cfg.ConfigDir = primaryDir
	}
	return cfg, cfg.Validate()
}

// LoadFile loads one YAML path with the usual overlays. An empty path uses discovery.
func LoadFile(path string) (Config, error) {
	return Load(Options{ConfigFile: path})
}

func (c Config) Managed() bool { return c.managed }

func (c *Config) applyDefaults() {
	d := Defaults()
	if c.ConfigFile == "" {
		c.ConfigFile = d.ConfigFile
	}
	if c.ConfigDir == "" {
		c.ConfigDir = d.ConfigDir
	}
	if c.Server.ListenAddr == "" {
		c.Server.ListenAddr = d.Server.ListenAddr
	}
	if c.Library == "" {
		c.Library = d.Library
	}
	if c.Home == "" {
		c.Home = d.Home
	}
	if c.Crate == "" {
		c.Crate = d.Crate
	}
	if c.Auth.TokenTTL == "" {
		c.Auth.TokenTTL = d.Auth.TokenTTL
	}
	if c.Schedule.CheckInterval == "" {
		c.Schedule.CheckInterval = d.Schedule.CheckInterval
	}
}

func (c *Config) applyCLI(opts Options) {
	if opts.ConfigDir != "" {
		c.ConfigDir = opts.ConfigDir
	}
	if opts.Library != "" {
		c.Library = opts.Library
	}
	if opts.Home != "" {
		c.Home = opts.Home
	}
	if opts.Crate != "" {
		c.Crate = opts.Crate
	}
	if opts.GitHubToken != "" {
		c.GitHubToken = opts.GitHubToken
	}
}

func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.Server.ListenAddr); err != nil {
		return fmt.Errorf("server.listen_addr: %w", err)
	}
	if c.TLS.Enabled && (c.TLS.CertFile == "" || c.TLS.KeyFile == "") {
		return fmt.Errorf("tls.cert_file and tls.key_file are required when tls.enabled")
	}
	if _, err := c.TokenTTL(); err != nil {
		return err
	}
	if _, err := c.CheckInterval(); err != nil {
		return err
	}
	if !c.Auth.Enabled && !c.ListenLoopback() && !c.Server.InsecureAllowWithoutAuth {
		return fmt.Errorf("auth.enabled must be true when listen_addr is not loopback, or set server.insecure_allow_without_auth")
	}
	return nil
}

func (c Config) ListenLoopback() bool {
	host, _, err := net.SplitHostPort(c.Server.ListenAddr)
	if err != nil {
		return false
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (c Config) TokenTTL() (time.Duration, error) {
	d, err := time.ParseDuration(c.Auth.TokenTTL)
	if err != nil {
		return 0, fmt.Errorf("auth.token_ttl: %w", err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("auth.token_ttl must be positive")
	}
	return d, nil
}

func (c Config) CheckInterval() (time.Duration, error) {
	if strings.TrimSpace(c.Schedule.CheckInterval) == "" || c.Schedule.CheckInterval == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(c.Schedule.CheckInterval)
	if err != nil {
		return 0, fmt.Errorf("schedule.check_interval: %w", err)
	}
	if d < 0 {
		return 0, fmt.Errorf("schedule.check_interval must be >= 0")
	}
	return d, nil
}

func RuntimePath(home string) string {
	return filepath.Join(home, "server.json")
}

func LoadRuntime(home string, base Config) (Config, error) {
	data, err := os.ReadFile(RuntimePath(home))
	if err != nil {
		if os.IsNotExist(err) {
			return base, nil
		}
		return Config{}, err
	}
	merged := configMap(base)
	var overlay map[string]any
	if err := json.Unmarshal(data, &overlay); err != nil {
		return Config{}, err
	}
	mergeMaps(merged, overlay)
	cfg, err := decodeMap(merged)
	if err != nil {
		return Config{}, err
	}
	cfg.managed = base.managed
	cfg.applyDefaults()
	return cfg, cfg.Validate()
}

func SaveRuntime(home string, cfg Config) error {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	safe := cfg.Redacted()
	safe.GitHubToken = cfg.GitHubToken
	safe.Auth.SigningKey = cfg.Auth.SigningKey
	data, err := json.MarshalIndent(safe, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := RuntimePath(home) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, RuntimePath(home))
}

func (c Config) Redacted() Config {
	out := c
	if out.GitHubToken != "" {
		out.GitHubToken = ""
	}
	out.Auth.SigningKey = ""
	return out
}

func (c Config) PublicBase() string {
	if strings.TrimSpace(c.Server.PublicURL) != "" {
		return strings.TrimRight(c.Server.PublicURL, "/")
	}
	scheme := "http"
	if c.TLS.Enabled {
		scheme = "https"
	}
	return scheme + "://" + c.Server.ListenAddr
}

func requireConfigFile(opts Options) error {
	path := opts.ConfigFile
	if path == "" {
		path = os.Getenv("PUNNET_CONFIG")
	}
	if path == "" || path == "config.yaml" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return nil
}

func discover(opts Options) (files, dirs []string, primary, primaryDir string) {
	d := paths.For("")
	addFile := func(path string) {
		if path == "" {
			return
		}
		if _, err := os.Stat(path); err == nil {
			files = appendUnique(files, path)
			primary = path
		}
	}
	addDir := func(path string) {
		if path == "" {
			return
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			dirs = appendUnique(dirs, path)
			primaryDir = path
		}
	}
	addFile(d.SystemConfigFile)
	addDir(d.SystemConfigDir)
	addFile(d.UserConfigFile)
	addDir(d.UserConfigDir)
	if _, err := os.Stat("config.yaml"); err == nil {
		addFile("config.yaml")
		addDir("config.d")
	}
	if v := os.Getenv("PUNNET_CONFIG"); v != "" {
		files = appendUnique(files, v)
		primary = v
		if opts.ConfigDir == "" && os.Getenv("PUNNET_CONFIG_DIR") == "" {
			addDir(filepath.Join(filepath.Dir(v), "config.d"))
		}
	}
	if v := os.Getenv("PUNNET_CONFIG_DIR"); v != "" {
		dirs = appendUnique(dirs, v)
		primaryDir = v
	}
	if opts.ConfigFile != "" {
		if _, err := os.Stat(opts.ConfigFile); err == nil {
			files = appendUnique(files, opts.ConfigFile)
		} else if opts.ConfigFile != "config.yaml" {
			files = appendUnique(files, opts.ConfigFile)
		}
		primary = opts.ConfigFile
		if opts.ConfigDir == "" && os.Getenv("PUNNET_CONFIG_DIR") == "" {
			addDir(filepath.Join(filepath.Dir(opts.ConfigFile), "config.d"))
		}
	}
	if opts.ConfigDir != "" {
		dirs = appendUnique(dirs, opts.ConfigDir)
		primaryDir = opts.ConfigDir
	}
	if primary == "" {
		primary = d.ConfigFile
	}
	if primaryDir == "" {
		primaryDir = d.ConfigDir
	}
	return files, dirs, primary, primaryDir
}

func overlayYAMLFile(dst map[string]any, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var overlay map[string]any
	if err := yaml.Unmarshal(data, &overlay); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	mergeMaps(dst, overlay)
	return nil
}

func overlayConfigDir(dst map[string]any, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := overlayYAMLFile(dst, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func overlayEnv(dst map[string]any) {
	set := func(key, value string) {
		if value != "" {
			dst[key] = value
		}
	}
	set("config_file", os.Getenv("PUNNET_CONFIG"))
	set("config_dir", os.Getenv("PUNNET_CONFIG_DIR"))
	set("library", os.Getenv("PUNNET_LIBRARY"))
	set("home", os.Getenv("PUNNET_HOME"))
	if v := os.Getenv("PUNNET_CRATE"); v != "" {
		dst["crate"] = v
	} else if v := os.Getenv("CRATE"); v != "" {
		dst["crate"] = v
	}
	if v := os.Getenv("PUNNET_GITHUB_TOKEN"); v != "" {
		dst["github_token"] = v
	} else if v := os.Getenv("GITHUB_TOKEN"); v != "" {
		dst["github_token"] = v
	}
	if v := os.Getenv("PUNNET_SIGNING_KEY"); v != "" {
		auth, _ := dst["auth"].(map[string]any)
		if auth == nil {
			auth = map[string]any{}
		}
		auth["signing_key"] = v
		dst["auth"] = auth
	}
}

func configMap(cfg Config) map[string]any {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := yaml.Unmarshal(data, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func decodeMap(m map[string]any) (Config, error) {
	data, err := yaml.Marshal(m)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func mergeMaps(dst, src map[string]any) {
	if dst == nil || src == nil {
		return
	}
	for k, v := range src {
		if sm, ok := asMap(v); ok {
			if dm, ok := asMap(dst[k]); ok {
				mergeMaps(dm, sm)
				dst[k] = dm
				continue
			}
		}
		dst[k] = v
	}
}

func asMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[fmt.Sprint(k)] = val
		}
		return out, true
	default:
		return nil, false
	}
}

func appendUnique(list []string, value string) []string {
	if value == "" {
		return list
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		abs = value
	}
	for _, existing := range list {
		other, err := filepath.Abs(existing)
		if err != nil {
			other = existing
		}
		if other == abs {
			return list
		}
	}
	return append(list, value)
}

func stringValue(v any) string {
	if v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}
