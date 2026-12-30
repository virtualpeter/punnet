# punnet

<img src="internal/httpapi/ui/icon.png" width="96" alt="Punnet">

punnet keeps the list of Mac apps you care about, watches for new versions, and builds PKGs with crate. Jamf runs the install and update.

[applecrate](https://github.com/virtualpeter/applecrate) (`crate`) builds a `.pkg` from a known source. [buddy](https://github.com/virtualpeter/buddy) talks to Jamf.

The library is the git-tracked recipe tree. Homebrew, Installomator, and AutoPkg can be searched as optional hints while adding an app. They are not required, and they are not the library.

## Install

```bash
git clone <repository-url>
cd punnet
make build
```

`make help` lists the other targets, including cross-builds, the MDM plist, and macOS packaging.

`punnet build` uses `crate` from config, `--crate`, `PUNNET_CRATE` or `CRATE`, `PATH`, then the usual install locations such as `/usr/local/bin/crate`.

## Usage

```bash
punnet status
punnet show santa
punnet check
punnet check --id santa
punnet build
punnet build --id santa
punnet history santa
punnet inspect --id santa
punnet prune --id santa
punnet set google-chrome --retain 2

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

`punnet build` builds every library app. `punnet build --id <id>` builds one. PKG files are written to `$PUNNET_HOME/pkgs` unless `--out` is set. `--check` forces a fresh version check first. `--force` rebuilds even when the same version is already built. After a successful build, punnet writes a sidecar manifest next to the PKG, inspects the local file, and keeps the last N builds for that product ID.

`punnet history` lists observed versions, when they were first seen, vendor publish time when the feed provides it, download URL, whether the PKG was a vendor installer or a crate rebuild, and whether the file is still local. `punnet history santa` shows one product. `punnet show santa` includes a short history tail.

`punnet inspect` rechecks kept PKGs: SHA-256, and on macOS `pkgutil --check-signature` for signer, team ID, and certificate expiry. Crate rebuilds are unsigned today. Vendor passthrough PKGs usually keep the vendor signature.

`punnet prune` applies retention without building. The default is to keep the last 3 PKG+manifest pairs per product ID. `retain` on a recipe overrides that, and `punnet set <id> --retain N` writes it. Tracked lines such as `amazon-corretto-17` each keep their own last N. History files keep hash, size, origin, and signature stats after a PKG is tidied.

GitHub release checks use `PUNNET_GITHUB_TOKEN` or `GITHUB_TOKEN` when set.

## Config

Every path has an OS default and a config key. Command-line flags override the loaded config.

| Key | macOS | Linux | Windows |
| --- | --- | --- | --- |
| `config_file` | `~/Library/Application Support/punnet/config.yaml` | `~/.config/punnet/config.yaml` | `%AppData%\punnet\config.yaml` |
| `config_dir` | `~/Library/Application Support/punnet/config.d` | `~/.config/punnet/config.d` | `%AppData%\punnet\config.d` |
| `library` | `./library` when present, else Application Support | `./library` when present, else `/usr/share/punnet/library` | `./library` when present, else `%LocalAppData%\punnet\library` |
| `home` | existing `~/.local/share/punnet`, else Application Support | `~/.local/share/punnet` | `%LocalAppData%\punnet` |
| `crate` | `/usr/local/bin/crate` or Homebrew, else `PATH` | `/usr/local/bin/crate` or `/usr/bin/crate`, else `PATH` | `%ProgramData%\punnet\crate.exe` or Program Files, else `PATH` |

System installs also read `/Library/Application Support/punnet/` on macOS, `/etc/punnet/` and `/var/lib/punnet` on Linux, and `%ProgramData%\punnet\` on Windows.

Load order is OS defaults, discovered `config.yaml` files, `config.d` drop-ins in lexical order, environment variables, macOS managed preferences, then `--config`, `--config-dir`, `--library`, `--home`, `--crate`, and `--github-token`.

```bash
cp config.example.yaml config.yaml
punnet --config config.yaml status
punnet --crate /opt/crate/bin/crate build --id santa
```

On macOS, MDM can force the same keys through the application preference domain `virtualpete.punnet.cli`. punnet reads `/Library/Managed Preferences/virtualpete.punnet.cli.plist` and the matching user Managed Preferences file. Forced keys win over files and the environment. The dashboard cannot change a forced config.

```bash
make managed-plist
```

That writes `dist/virtualpete.punnet.cli.plist` for Jamf Application & Custom Settings. `punnet managed-plist` prints the current config as the same plist, and includes the current library as a `products` dictionary when the library is not empty.

When the managed profile contains `products`, that dictionary is the library. Each key is a product id and holds the same fields as `recipe.json`, plus the matching `crate.json` object. punnet writes those products under the home `library` cache so crate builds can still read `crate.json` from disk. Dashboard and CLI add, set, and delete then refuse library edits. Without `products`, punnet reads the `library` directory from config as usual.

```xml
<key>products</key>
<dict>
  <key>santa</key>
  <dict>
    <key>name</key>
    <string>Santa</string>
    <key>bundle_id</key>
    <string>com.northpolesec.santa</string>
    <key>check</key>
    <dict>
      <key>kind</key>
      <string>github-releases</string>
      <key>repo</key>
      <string>northpolesec/santa</string>
      <key>asset</key>
      <string>^santa-[0-9.]+\.dmg$</string>
    </dict>
    <key>crate</key>
    <dict>
      <key>com.northpolesec.santa</key>
      <dict>
        <key>app</key>
        <string>{url}</string>
      </dict>
    </dict>
  </dict>
</dict>
```

## macOS package

```bash
make package
make signed-package
```

The package installs `/usr/local/bin/punnet`, the system config under `/Library/Application Support/punnet/`, and a LaunchDaemon at `/Library/LaunchDaemons/virtualpete.punnet.cli.plist`. The packaged config listens on `0.0.0.0:47932` over HTTP with auth enabled. Developer defaults in `config.example.yaml` stay on `127.0.0.1:8080`.

The installer creates a dedicated `_punnet` role account, gives that account the home, library cache, packages, and logs, and leaves the LaunchDaemon plist and packaged `config.yaml` owned by `root:wheel`. The daemon runs `punnet serve` as `_punnet`. Port 47932 is above 1024, so that account can bind it without root. `make sign`, `make notarize`, and `make staple` follow the same Developer ID flow as crate.

## Server

`punnet serve` runs the dashboard, admin API, scheduler, and public package repo.

```bash
cp config.example.yaml config.yaml
punnet serve --config config.yaml
```

The first start with auth enabled and no users prompts for an admin username and password, then exits. Start `punnet serve` again and open `http://127.0.0.1:8080/ui/`. A LaunchDaemon has no terminal, so packaged `punnet serve` keeps listening when no users exist. Create the first admin with `punnet user add admin --password '…'`. The packaged daemon serves `http://<host>:47932/ui/`.

Roles are `readonly` and `admin`. Readonly users can view products, history, jobs, config, and the library. Admin users can change config, edit the library, manage users, and run Check and Build.

The dashboard can edit runtime settings, add or change library apps, and start a check or build. The scheduler checks the library on `schedule.check_interval` and, when `schedule.auto_build` is true, builds products whose checked version is not yet built.

Jamf and other clients download packages from the public repo:

```
GET /repo/catalog.json
GET /repo/pkgs/{bundle-id}-{version}.pkg
GET /repo/{id}/latest.pkg
```

Versioned PKG URLs send a SHA-256 ETag, `Accept-Ranges: bytes`, and a long cache lifetime. `latest.pkg` is revalidated on each request. Catalog JSON, sidecar JSON, API JSON, and the dashboard are gzip-compressed when the client asks for it. PKG bodies are served as stored so Range requests and resume work.

## Library

The library is the source of truth for which apps you track, how to check them, and how crate should package them. Keep that tree in git, or put the same definitions in the MDM `products` dictionary.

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

By default punnet reads `./library` when that directory exists, otherwise `library` beside the `punnet` binary, otherwise the OS library path. Point at another recipe tree, including a separate library repo, with `library` in config, `--library`, or `PUNNET_LIBRARY`. When MDM `products` are present, that list replaces the library directory.

Last seen versions, hint indexes, history, and built PKGs stay out of the library. On a Mac that already has `~/.local/share/punnet`, that directory stays the home:

```
~/.local/share/punnet/punnet.db
~/.local/share/punnet/pkgs/
~/.local/share/punnet/pkgs/com.northpolesec.santa-2026.11.pkg
~/.local/share/punnet/pkgs/com.northpolesec.santa-2026.11.json
```

A new macOS install uses `~/Library/Application Support/punnet`. Linux uses `~/.local/share/punnet`. Windows uses `%LocalAppData%\punnet`.

`punnet.db` holds the watch snapshot, job queue and logs, product timelines, hint indexes, dashboard users, and serve runtime settings. Config YAML, `config.d`, and managed preferences stay files. On first open, punnet imports any older `state.json`, `jobs.json`, `history/`, `logs/`, `hints/`, `users.json`, and `server.json` files and renames them with a `.migrated` suffix. A job that was still running is marked interrupted. Each PKG can have a sidecar manifest with origin, hash, size, inspect results, and a reserved `scan` object for later enterprise checks.

Override that directory with `home` in config, `--home`, or `PUNNET_HOME`.

Check kinds are `github-releases`, `sparkle`, `xml`, `json`, and `http`.

Company Portal is watched from Microsoft AutoUpdate XML, which is the vendor feed. Claude is watched from the Squirrel `RELEASES.json` feed; the packaging source is the matching vendor `.pkg`.

## Later

Richer history charts, virus scanning, and JCDS upload through buddy come after this slice.

## License

MIT. See [LICENSE](LICENSE).
