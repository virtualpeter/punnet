# punnet

punnet is the catalog, library, and version watch for Mac products you may want to package.

[applecrate](https://github.com/virtualpeter/applecrate) (`crate`) builds a `.pkg` from a known source. [buddy](https://github.com/virtualpeter/buddy) talks to Jamf. punnet decides which products exist, which ones you keep, and when a new upstream version appears.

Community catalogs such as Homebrew Cask, Installomator, and AutoPkg are imported as hints. They do not rewrite the library. Each product you curate lives in `library/<id>/recipe.json`.

## Install

```bash
git clone <repository-url>
cd punnet
make build
```

## Usage

```bash
punnet import homebrew
punnet import installomator
punnet import autopkg

punnet catalog
punnet catalog --hints
punnet wanted
punnet show google-chrome
punnet check
punnet hints
```

`punnet check` polls products marked `wanted` and stores the last seen version under `~/.local/share/punnet`. Override that directory with `PUNNET_HOME`. Point at another recipe tree with `PUNNET_LIBRARY`.

GitHub release checks use `PUNNET_GITHUB_TOKEN` or `GITHUB_TOKEN` when set.

## Library

```
library/google-chrome/recipe.json
library/santa/recipe.json
library/claude/recipe.json
library/microsoft-company-portal/recipe.json
library/xcode/recipe.json
```

Curation values are `catalog`, `wanted`, `held`, and `ignored`.

Check kinds are `github-releases`, `sparkle`, `xml`, `json`, and `http`.

Company Portal is watched from Microsoft AutoUpdate XML, which is the vendor feed. A Homebrew or Installomator change shows up as hint drift.

## Later

This first slice stops at catalog, library, and version watch. Later work is `punnet build` through crate, a `punnet serve` dashboard, and JCDS upload through buddy.

## License

MIT. See [LICENSE](LICENSE).
