# punnet

punnet keeps the list of Mac apps you care about, watches for new versions, and builds PKGs with crate. Jamf runs the install and update.

[applecrate](https://github.com/virtualpeter/applecrate) (`crate`) builds a `.pkg` from a known source. [buddy](https://github.com/virtualpeter/buddy) talks to Jamf.

The library is the git-tracked recipe tree. Homebrew, Installomator, and AutoPkg can be searched as optional hints while adding an app. They are not required, and they are not the library.

## Install

```bash
git clone <repository-url>
cd punnet
make build
```

`punnet build` needs the `crate` binary on `PATH`, or set `CRATE` to its location.

## Usage

```bash
punnet status
punnet show santa
punnet check
punnet check --id santa
punnet build
punnet build --id santa

punnet add santa --name Santa --check github-releases --repo northpolesec/santa --asset '^santa-[0-9.]+\\.dmg$' --bundle-id com.northpolesec.santa
punnet set santa --app-name Santa.app
punnet set microsoft-company-portal --track major
punnet set microsoft-company-portal --adopt
punnet set amazon-corretto --track major --track-lines 17,21,25

punnet search standalone excel installer
punnet add --from-hint installomator:microsoftexcel
punnet search amazon corretto
punnet add amazon-corretto
punnet add amazon-corretto --track-lines 17,21,25
```

`punnet status` is the list of apps you care about, with last version and build state.

`punnet add` writes `recipe.json` and `crate.json` into the library. Use `--app-name App.app` when crate should rebuild from an app in the archive. Omit it when the download is a vendor pkg, or a disk image that already contains one. `punnet set` changes an app already in the library. `--track major`, `--track minor`, or `--track patch` keeps that app on the current version line. `--track-lines 17,21,25` maintains several lines of one product at once. `--adopt` moves a single tracked line to the latest upstream version.

`punnet search` looks through community catalogs when you want a shortcut. Products with several majors, such as Amazon Corretto, are shown as one row. Add the product with `punnet add amazon-corretto`. That keeps the Corretto LTS majors. Pass `--track-lines 17,21,25` to keep a different set. A single-product match can be added with `punnet add santa` or `punnet add --from-hint source:id`. If no hint is usable, add the app with `punnet add` and a vendor check. Search imports any missing hint indexes; `punnet import homebrew|installomator|autopkg` refreshes one index.

`punnet check` polls every library app and stores the last seen version in `PUNNET_HOME`. `punnet check --id <id>` checks one app.

`punnet build` builds every library app. `punnet build --id <id>` builds one. PKG files are written to `$PUNNET_HOME/pkgs` unless `--out` is set. `--check` forces a fresh version check first. `--force` rebuilds even when the same version is already built.

GitHub release checks use `PUNNET_GITHUB_TOKEN` or `GITHUB_TOKEN` when set.

## Library

The library is the source of truth for which apps you track, how to check them, and how crate should package them. Keep that tree in git.

```
library/google-chrome/recipe.json
library/google-chrome/crate.json
library/santa/recipe.json
library/santa/crate.json
library/claude/recipe.json
library/claude/crate.json
library/microsoft-company-portal/recipe.json
library/microsoft-company-portal/crate.json
```

`crate.json` may use `{url}` and `{version}`.

A recipe can say what a version change means:

```json
"track": {
  "within": "major",
  "line": "5"
}
```

`within` is `latest`, `major`, `minor`, or `patch`. The default is `latest`, which follows every new upstream version. `major` accepts updates that keep the current major, and holds when the major changes. `minor` and `patch` do the same for those components. `line` pins the accepted line in git. If `line` is omitted, punnet uses the last accepted version. `punnet status` shows `held` when upstream has left that line. `punnet set <id> --adopt` writes the new line into the recipe.

When a feed can still provide the tracked version, check and build stay on that version. When the download URL always points at latest, build stays on the held version only if that URL still contains it.

Some products, such as Amazon Corretto, keep several majors in service at once. List those lines on the same recipe:

```json
"id": "amazon-corretto",
"check": {
  "kind": "github-releases",
  "repo": "corretto/corretto-{line}"
},
"download": {
  "url": "https://corretto.aws/downloads/latest/amazon-corretto-{line}-aarch64-macos-jdk.pkg"
},
"track": {
  "within": "major",
  "lines": ["17", "21", "25"]
}
```

`{line}` is replaced in the check, download, and `crate.json`. `punnet status` then shows `amazon-corretto-17`, `amazon-corretto-21`, and `amazon-corretto-25` as separate packages. `punnet build --id amazon-corretto` builds every listed line.

By default punnet reads `./library` when that directory exists, otherwise `library` beside the `punnet` binary. Point at another recipe tree, including a separate library repo, with `PUNNET_LIBRARY`.

Last seen versions, hint indexes, and built PKGs stay out of the library:

```
~/.local/share/punnet/state.json
~/.local/share/punnet/hints/
~/.local/share/punnet/pkgs/
```

Override that directory with `PUNNET_HOME`.

Check kinds are `github-releases`, `sparkle`, `xml`, `json`, and `http`.

Company Portal is watched from Microsoft AutoUpdate XML, which is the vendor feed. Claude is watched from the Squirrel `RELEASES.json` feed; the packaging source is the matching vendor `.pkg`.

## Later

Dashboard and JCDS upload through buddy come after this build slice.

## License

MIT. See [LICENSE](LICENSE).
