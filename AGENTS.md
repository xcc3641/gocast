# AGENTS.md

Gocast is a macOS launcher written in Go with MyGo 1.0's native UI. Module `gocast`. Before changing a view, read "MyGo 1.0 basics" in `docs/dev-notes.md`: a view runs once, and only what is bound to state changes.

## Layout

- `main.go`: the entry point. It only calls `app.Run()`.
- `internal/app/`: the app (package `app`): search panel, floating terminal, clipboard history, calculator, notes window, Settings, tray, updates. `notesweb/` is the notes editor's web page (TypeScript); its build, `dist/`, is committed. `helpers_test.go` holds `TestMain` and the fakes the tests share.
- `internal/`: the other packages: `apps`, `search`, `usage`, `presets`, `settings`, `shortcut`, `running`, `clipboard`, `calc`, `notes`, `notesync` (the notes in iCloud Drive), `fswatch` (told of changes in a folder), `sysact` (the system and window actions), `sysfmt`, `keepawake`, `uninstall`, `termhost` (the process the terminals run in), `rex` and `herdr` (clients of other terminal servers), `ghosttyconf` and `termfonts` (the terminal's Ghostty look), `cli` (the `gocast` command, which `main.go` also is) and `cliinstall` (its link in `/usr/local/bin`).
- `locales/`: the UI text catalogs (`en.json` is the source, `zh-Hans.json`); `mygo generate` writes `catalog_gen.go`, with a `mygo` of the version in go.mod (CONTRIBUTING.md). mygo.config.ts's `i18n.dir` points here.
- `icon/`: the icons, drawn by `make-icon.py`; `icon.go` embeds the PNGs the app draws. Never edit the PNGs by hand.
- `scripts/`: `gen-third-party-notices.go`, which writes `THIRD_PARTY_NOTICES.md`, and the license texts it uses.
- `docs/`: `design.md` (the design spec, wins on any conflict), `copy.md` (the UI text), `dev-notes.md`.
- `resources/`: what `mygo build` copies into the bundle as it is: the translated Info.plist texts and `bin/gocast`, the command, a link to the executable.
- `mygo.config.ts`: the app's configuration. `entitlements.plist`: what the app is signed with.
- `CONTRIBUTING.md` (setup and checks), `RELEASING.md` (cutting a release), `CHANGELOG.md`.

## Tests

Only write a test for behaviour that can actually break. If the code under test could change without the test noticing, or the test would fail on a harmless rewording, don't write it.

**Write tests for:**

- What input does: keys, clicks and typing in the search panel, the floating terminal, the clipboard history and Settings, and the state or effect they lead to (which row is chosen, what opens, which shortcut gets registered, what is saved).
- Logic that doesn't need a view: search and ranking, the calculator, presets, settings and their files, shortcuts and their glyphs, the clipboard store, moving the data folder.
- A regression you just fixed. Say in the test's comment what went wrong.

**Don't write tests that:**

- Check that a list of labels shows on screen. That repeats the view code and breaks whenever the wording changes.
- Check default settings or the order of rows in a form.
- Test MyGo itself, for example that an animation moves from 0 to 1.
- Depend on the wall clock. Pass a fixed time (as `clipNow` does) and move a `ui.Tester` on with `Advance`, rather than sleeping or reading the time twice and hoping.

**Never touch the real system.** No test may open, hide or quit apps, register global shortcuts, read or write the real pasteboard, post key events, change system settings, use the keychain, or read or write `~/Library/Application Support/com.hugo.gocast` (or the old `dev.gocast.app`). A CI runner with no login session crashes on some of these, and a test must not act on the user's Mac.

**How:**

- Everything the app asks the system goes through a package variable (`sysIsRunning`, `sysOpen`, `globalShortcuts`, `fileExists`, the `clip*` functions, ...). Tests swap it for a fake (the clipboard store takes a `memPasteboard`) and restore the real one with `defer` or `t.Cleanup`. Fakes more than one test file needs go in `internal/app/helpers_test.go`, as the running apps (set up in `TestMain`) and `useFakeShortcuts` do. When you add a new call to the system, add its variable and its fake too.
- Give every test its own data folder with `t.TempDir()`.
- Build views with `ui.NewTester` (see `panelTester`, `testLauncher`), set the language with `inLocale`, and check the app's state afterwards.
- Look at UI changes in the running app (`docs/dev-notes.md`, Run); don't assert on screenshots.
- Start each test with a one-sentence comment saying the behaviour it checks, in the style of the code.

## Before committing

```sh
gofmt -l .          # must print nothing
go vet ./...
go test ./...
```

`go test ./...` does a tenth of `internal/notesync`'s random scenes, always the same ones, and less of its slowest tests. After a change in `internal/notesync` or `internal/setsync`, run them all, in a minute or two: `GOCAST_SYNC_ALL=1 go test ./internal/notesync ./internal/setsync`. CI does so for such a change and for a release's tag. A new random simulation takes its seeds from `someSeeds`.

`mygo vet` and `go run scripts/gen-third-party-notices.go -check` run in CI too. Run a new UI test with `-count=5`. Fix or delete a flaky test; don't retry it.
