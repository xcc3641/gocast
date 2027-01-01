# Contributing to Gocast

Thanks for helping. Bug reports and feature ideas go in the issue tracker;
security problems go through the private channel in [SECURITY.md](SECURITY.md).
Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

## Prerequisites

- macOS 13 or later on Apple silicon. Gocast builds arm64 only for now.
- Go 1.27.3 or later (the `go` line of [go.mod](go.mod)). With an older Go
  1.21+ installed, the default `GOTOOLCHAIN=auto` downloads the right one.
- The `mygo` command-line tool of [MyGo](https://github.com/egoist/mygo),
  at the version go.mod pins. From the repository root:

  ```sh
  go install "github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
  ```

  It goes to `$(go env GOPATH)/bin` (usually `~/go/bin`), which needs to be
  on your `PATH`. Install it again whenever go.mod moves to another MyGo
  version: `mygo` generates code for its own version. Use this command
  rather than `@latest`, which can be another version than the beta of
  MyGo 1.0 that Gocast uses. `mygo doctor` checks the setup.
- Node.js 22.6 or later (or Bun), which `mygo` runs
  [mygo.config.ts](mygo.config.ts) with.

## Build and run

```sh
go run .            # build and start Gocast
mygo dev            # or: a "Gocast Dev" app bundle that rebuilds when you edit
go build -o build/gocast .
mygo build          # build/darwin-arm64/Gocast.app and gocast-<version>-arm64.dmg
```

Gocast is a menu-bar app: it has no Dock icon. Started by hand it shows the
search panel; quit it from the menu-bar icon (Quit Gocast) or with Ctrl-C.
`GOCAST_APPEARANCE=dark` (or `light`) and `MYGO_LOCALE=en` (or `zh-Hans`)
force the appearance and the language for one run, which is handy for
checking both themes and both languages. `GOCAST_POINTER=x,y` makes the
floating terminal take that point as the pointer's, for screenshots of the
Near Pointer position without moving the real pointer.

A development build shares its data with an installed Gocast, in
`~/Library/Application Support/com.hugo.gocast/`. More details, including
how to drive the app with `mygo-automation`, are in
[docs/dev-notes.md](docs/dev-notes.md).

## Checks

Run these before sending a change; CI runs the same:

```sh
gofmt -l .          # must print nothing
go vet ./...
mygo vet
go test ./...
go run scripts/gen-third-party-notices.go -check
```

`go test ./...` does a tenth of the notes sync's random scenes. After a change
in `internal/notesync` or `internal/setsync`, run them all, in a minute or
two, as CI then does too:

```sh
GOCAST_SYNC_ALL=1 go test ./internal/notesync ./internal/setsync
```

Changes that touch the UI also need a run of the app in light and dark
appearance, in English and Simplified Chinese.

## The notes editor

The notes window's editor is a web page, CodeMirror 6 over the note's
Markdown (design.md 11.13), in `internal/app/notesweb` (TypeScript). Go
embeds its build, `notesweb/dist`, which is committed: `go build` needs no
Node. After changing anything under `notesweb/src` or its packages:

```sh
cd internal/app/notesweb
npm install         # once, and after package.json changes
npm run build       # rewrites dist/ and bundled.json
npm test            # node --test: the editor's logic without a browser
npm run typecheck
```

and commit `dist/` and `bundled.json` with the change; when the bundled
packages change, run the third-party notices script too (below).

## Project layout

| Path | What |
| --- | --- |
| `main.go` | The entry point; it only calls `app.Run` |
| `internal/app/` | The app (package `app`) |
| `internal/app/app.go` | App setup, single instance, global shortcuts, settings, quitting |
| `internal/app/launcher.go`, `suggest.go` | The search panel: field, results, actions capsule, ⌘K menu; its list under an empty query |
| `internal/app/clip*.go`, `calc*.go`, `actions.go` | In the search panel: the clipboard history, the calculator, the system and window actions |
| `internal/app/termpanel.go`, `term*.go` | The floating terminal: tabs, banners, show and hide; split panes, its look, where its tabs run |
| `internal/app/prefs.go`, `hotkeyprefs.go`, `clipprefs.go` | The Settings window |
| `internal/app/tray.go`, `updates.go` | The menu-bar icon and menu; updates without a window (checks, the new version pill, About's status line) |
| `internal/app/kit.go`, `theme.go` | Shared components and the color tokens they draw with |
| `internal/app/notes.go`, `note*.go` | The notes window; `notepage.go` hosts the editor page, `notesweb/` is its source |
| `internal/app/helpers_test.go` | `TestMain` and the fakes the tests share |
| `internal/` | Also: app scanning, search and pinyin matching, usage ranking, presets, settings, shortcuts, running apps, clipboard, calculator, notes, system actions, the terminal host |
| `internal/cli/`, `internal/cliinstall/`, `internal/app/remote.go` | The `gocast` terminal command; installing it; the app's side of it |
| `locales/` | The UI text: `en.json` (source) and `zh-Hans.json`; `catalog_gen.go` is generated |
| `icon/` | The icons, with `make-icon.py`, which draws them; `icon.go` embeds the ones the app draws |
| `docs/` | `design.md` (the design spec), `copy.md` (the UI text), `dev-notes.md` |
| `scripts/` | `gen-third-party-notices.go` and the license texts it uses |
| `install.sh` | The install script `mygo build` writes, kept here so people can read it; the release carries the same file |
| `resources/darwin/` | What `mygo build` copies into the bundle: translated Info.plist texts, and `bin/gocast`, the command's link |
| `entitlements.plist` | The entitlements `mygo build` signs the app with (`macos.entitlements` in mygo.config.ts) |

See [AGENTS.md](AGENTS.md) for how the tests are written, and "MyGo 1.0
basics" in [docs/dev-notes.md](docs/dev-notes.md) before changing a view.

## UI and text

- UI changes follow [docs/design.md](docs/design.md). If a change needs
  the design to change, update or discuss design.md first; where the code
  has to deviate, write it down under "Deviations from design.md" in
  docs/dev-notes.md.
- All user-facing text goes through the catalogs, `locales/en.json` and
  `locales/zh-Hans.json`, never as literals in the code.
  [docs/copy.md](docs/copy.md) is the source of the wording: add or change
  the text there, then in both catalogs. After editing a catalog, run
  `mygo generate` (it rewrites `locales/catalog_gen.go`) and
  `mygo i18n check`.

## Adding a setting or a shortcut

An ordinary setting, one value that the user's Macs have in common, is in
three places:

1. `internal/settings/settings.go`: a field of `Settings`, `omitempty` and
   with its zero value the default, and a row at the end of `Table`, with its
   key in the sync. One that each Mac has for itself goes in `OnlyHere`
   instead; a test fails for a field that is in neither.
2. Its line on its page of Settings: `p.toggle(k, &p.g.settings.Field, true,
   label)` for a switch, which shows, saves and follows the setting. Another
   widget shows the signal of `p.live`.
3. Its texts (below).

If something has to happen as it changes, here or on another Mac, that is a
line in `followSettings` (`internal/app/setlocal.go`). Names in settings.json
and keys of the sync stay as released: older versions read them too. The
files in `testdata` are what 0.6.1 wrote and are not to be made again.

One of Gocast's own shortcuts is a field of `Settings` with a row in
`Shortcuts` beside `Table`, its key beginning with `shortcut/`; a field of
`ownKeys` with a row in `ownShortcuts` (`internal/app/ownshortcuts.go`), in
the same order, with what it does; and its texts. Its tile, its row in the
list, the clashes and the sync come from those.

## Commits and pull requests

- Keep a pull request to one change, with tests where the logic allows
  (`go test` runs without a window).
- Fill in the [pull request template](.github/pull_request_template.md):
  what changed, why, how you tested it, and light and dark screenshots for
  UI changes.
- Write commit messages that say what changed and why, in the imperative
  ("Fix …", "Add …"). Reference the design.md or copy.md section a change
  implements.
- Changes that users notice get a line under an `## [Unreleased]` section
  of [CHANGELOG.md](CHANGELOG.md), in Chinese and English.
- By contributing you agree that your contribution is licensed under the
  [Apache License 2.0](LICENSE).

## Third-party notices

[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) holds the licenses of
everything compiled into or bundled with the app, and `mygo build` copies it
into `Gocast.app/Contents/Resources`. It is generated; do not edit it by
hand. After any change to go.mod or go.sum, or to the packages the notes
editor bundles (`internal/app/notesweb/bundled.json`), run:

```sh
go run scripts/gen-third-party-notices.go
```

and commit the result. The script reads the module cache, so it works
offline once the modules are downloaded. The texts of libghostty-vt's
components, which are not in the module cache, are kept in
`scripts/notices/`; when MyGo moves to another Ghostty commit the script
stops and asks for them to be checked and updated. So are the texts of the
notes editor's npm packages, in `scripts/notices/notesweb/` (copied from
their `LICENSE` in `node_modules`): a package bundled without one stops the
script.

## Releasing

The release procedure is in [RELEASING.md](RELEASING.md).
