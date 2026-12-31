package store

const schema = `
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runtime_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
  username TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL,
  disabled INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS product_state (
  id TEXT PRIMARY KEY,
  version TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL DEFAULT '',
  upstream_version TEXT NOT NULL DEFAULT '',
  upstream_url TEXT NOT NULL DEFAULT '',
  held INTEGER NOT NULL DEFAULT 0,
  checked_at TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  built_version TEXT NOT NULL DEFAULT '',
  built_url TEXT NOT NULL DEFAULT '',
  built_path TEXT NOT NULL DEFAULT '',
  built_at TEXT NOT NULL DEFAULT '',
  build_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS history_versions (
  product_id TEXT NOT NULL,
  version TEXT NOT NULL,
  url TEXT NOT NULL DEFAULT '',
  upstream_version TEXT NOT NULL DEFAULT '',
  held INTEGER NOT NULL DEFAULT 0,
  first_seen_at TEXT NOT NULL DEFAULT '',
  published_at TEXT NOT NULL DEFAULT '',
  last_seen_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (product_id, version)
);

CREATE TABLE IF NOT EXISTS history_builds (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  product_id TEXT NOT NULL,
  version TEXT NOT NULL,
  built_at TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  origin TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  inspect_json TEXT NOT NULL DEFAULT '',
  removed_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (product_id, version) REFERENCES history_versions(product_id, version)
);

CREATE TABLE IF NOT EXISTS jobs (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  product TEXT NOT NULL DEFAULT '',
  parent TEXT NOT NULL DEFAULT '',
  lane TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  log TEXT NOT NULL DEFAULT '',
  force INTEGER NOT NULL DEFAULT 0,
  force_check INTEGER NOT NULL DEFAULT 0,
  started_at TEXT NOT NULL DEFAULT '',
  ended_at TEXT NOT NULL DEFAULT '',
  position INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS job_children (
  parent_id TEXT NOT NULL,
  child_id TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (parent_id, child_id)
);

CREATE TABLE IF NOT EXISTS product_runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  product_id TEXT NOT NULL,
  job_id TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  log TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL DEFAULT '',
  ended_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS product_runs_product ON product_runs(product_id, id);

CREATE TABLE IF NOT EXISTS hint_indexes (
  source TEXT PRIMARY KEY,
  fetched_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS hint_items (
  source TEXT NOT NULL,
  id TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL DEFAULT '',
  homepage TEXT NOT NULL DEFAULT '',
  team_id TEXT NOT NULL DEFAULT '',
  type TEXT NOT NULL DEFAULT '',
  check_kind TEXT NOT NULL DEFAULT '',
  check_url TEXT NOT NULL DEFAULT '',
  repo TEXT NOT NULL DEFAULT '',
  version_key TEXT NOT NULL DEFAULT '',
  version_path TEXT NOT NULL DEFAULT '',
  version_regex TEXT NOT NULL DEFAULT '',
  computed INTEGER NOT NULL DEFAULT 0,
  notes TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (source, id)
);
`
