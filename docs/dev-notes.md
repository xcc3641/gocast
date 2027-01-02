# Gocast dev notes

Gocast is written in Go with MyGo's native UI (the `ui` package). The one web view is the notes window's editor.
- Module `gocast`, bundle id `com.hugo.gocast` (earlier builds: `dev.gocast.app`).
- MyGo `v1.0.0-beta.20` (go.mod; the real module version, no `replace`). Gocast 0.3 used a fork of MyGo 0.11, whose UI was drawn anew each frame: see "MyGo 1.0 basics".

The sources, in priority order:
- `docs/design.md` (wins on any conflict)
- `docs/copy.md` (every string is in `locales/`)

## Run

```sh
export PATH=/opt/homebrew/bin:$HOME/go/bin:$PATH
cd "<project dir>"
go run .
```

Gocast is a menu-bar app (LSUIElement). It has no Dock icon and no app-switcher entry.
- Started by hand, it shows the search panel. Started at login, it shows nothing.
- To quit, use the tray menu (退出 Gocast) or Ctrl-C.
- Only one copy runs. A second launch shows the first one's search panel.

**Appearance.** `GOCAST_APPEARANCE=dark` (or `light`) forces Gocast's appearance and leaves the Mac's alone. Use it for screenshots and for checking both themes.

**Language.** `MYGO_LOCALE=en` (or `zh-Hans`) sets the UI language for one run and saves nothing. This is MyGo's own variable, the same one `mygo dev -lang` uses. Use it to check the longer English strings.

**Automation:**
1. `go build -o build/gocast . && MYGO_AUTOMATION=/tmp/gocast-auto/app.sock ./build/gocast`
2. `mygo-automation open --socket /tmp/gocast-auto/app.sock`

The windows are `w1` the search panel, `w2` the floating terminal, `w3` Settings and `w4` the notes, all made at launch, hidden. `./build/gocast` run a second time shows the panel again. ⌘, in the panel opens Settings.

The automation plugin is always imported but listens only when `MYGO_AUTOMATION` is set. `mygo build` leaves it out (`mygo_noinspector`).

The single-instance lock is keyed by the app's name. An unpackaged build (`gocast`) therefore runs alongside an installed `Gocast.app`. The two share `~/Library/Application Support/com.hugo.gocast/`, but not their terminals: any build but the installed one runs its terminal host in `dev-terminals/<identifier>/` inside it (see "The terminal host").

For real window captures, `screencapture -x -o -l <CGWindowID>` works. Get the ID from `CGWindowListCopyWindowInfo`, filtered by PID.

## Release build

`mygo build -o <dir>` produces:
- `<dir>/darwin-arm64/Gocast.app`
- `<dir>/darwin-arm64/gocast-<version>-arm64.dmg` (not with `-skip-dmg`)

Release builds are signed with the Developer ID in `macos.signingIdentity` (mygo.config.ts) under the hardened runtime; `-sign -` builds ad-hoc. Contents/Resources holds `libghostty-vt.dylib` and, through `resources` in mygo.config.ts, `THIRD_PARTY_NOTICES.md`, `LICENSE` and `NOTICE`; and `bin/gocast`, the command, a link to the executable that is copied from `resources/darwin/` (it must stay a link: a copy would be a second signed executable, and isn't taken for the command). The default `<dir>` is `build/`. With `updates` in mygo.config.ts the output also has `darwin-arm64/install.sh` and `<dir>/SHA256SUMS`; without `MYGO_UPDATER_PRIVATE_KEY` it skips the update files ("Not signing an update"), which local builds don't need.

**App icon (design.md 1.6).** mygo.config.ts's `icon` is `icon/icon.png` (1024) and `macos.icon` is `icon/AppIcon.icon` (Icon Composer). With Xcode 26's `actool`, `mygo build` compiles the `.icon` into `Assets.car` (`CFBundleIconName` AppIcon, which macOS 26 draws with its glass, dark and tinted looks) and uses the `AppIcon.icns` that `actool` renders from it; without it (or if it fails) the `.icon` is skipped and the `.icns` is made from `icon.png`. `go run` / `go build` have no icon (no bundle). All the icon files come from `icon/make-icon.py` (the designer's; change the shapes there, never the PNGs by hand).

**Third-party notices.** `THIRD_PARTY_NOTICES.md` is generated: run `go run scripts/gen-third-party-notices.go` after any change to go.mod or the notes editor's packages (CI runs it with `-check`). It reads the license files of the compiled modules from the module cache, the license texts of libghostty-vt's components from `scripts/notices/`, and stops when MyGo bundles a libghostty-vt from another Ghostty commit than those texts describe.

## MyGo 1.0 basics

What differs from the 0.3 code, and what the code relies on. MyGo's own guides are `docs/ui/migration.md`, `docs/ui/rendering.md` and `docs/ui/windows.md` in its module (`go list -m -f '{{.Dir}}' github.com/egoist/mygo`).

- **The CLI matches go.mod.** Install `mygo` at the version go.mod has (CONTRIBUTING.md), again whenever that changes: it writes `locales/catalog_gen.go` for its own version's `i18n` package, and another version's may not compile.
- **A view runs once.** `ui.View(l.view)` builds the elements as the window is made, and only what is bound to something that changed runs again. An `if` or a value read in the view's body is therefore fixed at what it was then.
  - A window's state is mostly plain fields in a struct with a `model` (kit.go). Whatever changes them calls `changed()`, on the main thread (`Window.Update`, `mygo.RunOnMain`); without it the window stays as it was.
  - `l.of(fn)` is a binding of what `fn` derives from those fields, for a style, a text or a condition.
  - `ui.Show(cond, …)` has its children only while `cond` holds. `dyn(&l.model, key, body)` (`ui.DynamicOn`) makes `body` again when `key` changes, and only then: whatever `body` reads plainly must be in the key, or be bound inside it. `ui.For` is for lists.
  - Signals hold what widgets edit (the query, a list's choice, a switch). `Get` in a binding follows one; `Peek`, or `ui.Untrack`, reads it without following, as handlers do. `ui.Watch` acts on a change.
  - An element's `Draw` follows nothing: call `Repaint` when what it draws changes.
- **A hidden window draws no frame.** Changes made while it is out of sight show with the first frame after it shows, but AppKit orders the window in with the last frame it drew. The search panel would flash its previous content (search for clipboard, or the reverse). So `hide` veils it: opacity 0.004, not 0, for AppKit to still zoom it in. `ui.AfterFrame` unveils it once a frame drew, after `flushAnimations` hands that frame to the window server; `unveilLater` does so after 200 ms if no frame came. The view also has nothing in it while hidden, and is made anew at each showing.
- **The glass keeps its tint and border.** `NativeGlass` gives the element a `Draw` that cuts the hole the system's glass shows through, and it runs after the material and the border, erasing both. `panelGlass.AttachMaterial` (kit.go) therefore clears it with `Draw(nil)`, and `PaintMaterial` cuts the hole itself, then lays the tint. An element's own `Draw` has to come after its `Material`, or it is cleared too. `glass_test.go` checks this.
- **Clicks over the notes page.** The editor is a native web view under the window's UI and takes the pointer wherever nothing is painted over it. While a card is open, `backdrop` (noteview.go) covers it with a box, so a click outside only closes the card. The box stays in the tree and turns empty (no width) when off: MyGo gives the page the pointer back as boxes move, not as one that paints nothing goes away.
- **An update's first start.** MyGo keeps the version an update replaced, as `.Gocast.app.previous` beside the bundle, until the new one has started well: its first window, a normal quit, or `mygo.Updater.ConfirmStart`. Gocast may show no window for days, so `ready` (app.go) calls it 3 s after launch (`startProven`). If the first start ended sooner, the next launch puts the previous version back and opens it, and the failed one is not offered again. Gocast says nothing about it (`Updater.RolledBack` is not used).
  - The first update from 0.3.x can't roll back: 0.3's updater does the swap and keeps no previous version. If that start fails, the user has to install again by hand.
- **Building 0.3 code with the 1.0 CLI**, as for a fix to 0.3.x. With `i18n` in mygo.config.ts, `mygo build` rewrites `catalog_gen.go` for 1.0 and the build fails (`Catalog.Say undefined`). Either use a CLI built from the source of the fork 0.3's go.mod names, or, keeping the 1.0 one:
  1. restore the committed `locales/catalog_gen.go`;
  2. take the `i18n` block out of mygo.config.ts;
  3. add `CFBundleLocalizations: ["en", "zh-Hans"]` to `macos.infoPlist`, which that block otherwise writes.

  0.3.11 builds this way with beta.16's CLI (build only; the result was not run).

## Layout

| File | What |
| --- | --- |
| `main.go` | The entry point: it only calls `app.Run` (internal/app) |
| `internal/app/app.go` | App setup, single instance, global shortcuts (register / suspend while recording / change), settings, quit handling |
| `internal/app/launcher.go`, `suggest.go`, `hidden.go` | Search panel: field, results, actions capsule, ⌘K menu, notices; the list under an empty query; the items hidden from search |
| `internal/app/calc*.go`, `internal/calc` | The calculator: its card, the units' names, the exchange rates; the evaluation itself |
| `internal/app/clip*.go`, `internal/clipboard` | The clipboard history: its view in the search panel, its Settings page, the service; the store and the pasteboard |
| `internal/app/note*.go`, `notesweb/`, `internal/notes` | The notes window: state (`notes.go`), view, editor page, find, contents, cards; the page's source; the notes' files |
| `internal/app/termpanel.go` | Floating terminal (`plugins/terminal`): tabs, banners, end bar, show/hide, restored tabs, a host lost |
| `internal/app/termlook.go`, `internal/ghosttyconf`, `internal/termfonts` | What the terminal looks like, Gocast's look or Ghostty's; the user's Ghostty configuration; the fonts of that look |
| `internal/app/termsplit.go`, `termplace.go`, `termrename.go`, `cmdhints.go` | Split panes; where the panel shows and how it moves; renaming a tab; the hints while ⌘ is held |
| `internal/app/termbackend.go`, `termrex*.go`, `termherdr*.go`, `internal/rex`, `internal/herdr` | Where new tabs run (Settings › 悬浮终端 › 终端运行在): the backends' common side, Rex and herdr, and their clients |
| `internal/app/termhost.go` | Gocast's side of the terminal host: the connection and its request queue, a tab's `hostConn`, what a tab keeps in the host (`tabMeta`) |
| `internal/termhost` | The terminal host, which runs the terminals so that they outlive Gocast: the process (`Gocast --terminal-host`), its protocol, server and client |
| `internal/cli`, `internal/app/remote.go`, `notesadd.go` | The `gocast` command: arguments, socket, texts; Gocast's side, which carries out what it asks; adding and appending to notes |
| `internal/cliinstall` | Installing the command for Settings (copy.md 26.5): what is there now, the link in `/usr/local/bin`, the administrator prompt |
| `internal/app/prefs.go` | Settings window: 搜索与快捷键 (its page is `hotkeyprefs.go`), 悬浮终端 (the presets and their editor too), 剪贴板 (`clipprefs.go`), 通用, 关于 |
| `internal/app/kit.go` | Shared components (glass, capsules, rows, menus, keycaps) and the `model` the views follow |
| `internal/app/tray.go` | Tray icon and menu |
| `internal/app/updates.go` | Updates without a window: the checks and installs (`mygo.Updater`), relaunching by itself, the search panel's new version pill and 已更新到, About's status line |
| `internal/app/theme.go` | design.md 1.2 color tokens, the themes made of them, the terminal's colors |
| `internal/app/actions.go` | The system and window actions in the search panel and their hotkeys: names, icons, running them, their notices, the confirmation alerts, the Accessibility banner |
| `internal/sysact` | What the actions ask of macOS, behind `System` and `Windows` (fakes in the tests): the list of actions and their words, the window geometry and `Arranger` (Restore), the Mac's side (`system_darwin.go`, `windows_darwin.go`) |
| `internal/app/helpers_test.go` | `TestMain` and the fakes the tests share (running apps, global shortcuts, the actions) |
| `icon/` | The icons, all drawn by `make-icon.py`, and `icon.go`, which embeds the PNGs the app draws: `AppIcon.icon` and `icon.png` (the app's, also About's at 64), `tray.png` and `tray-awake.png` (tray, templates; the second while Keep Awake runs), `logo-template.png` (Gocast's mark in the search bar and the terminal's tab bar, tinted `textSecondaryOnGlass`) |
| `CHANGELOG.md` | Keep a Changelog; the version's section is the update's release notes |
| `scripts/gen-third-party-notices.go` | Writes `THIRD_PARTY_NOTICES.md`; `scripts/notices/` holds the texts that are not in the module cache |
| `internal/apps` | App scan, localized names |
| `internal/search` | Matching: substring, word initials, pinyin (full and initials), ranking |
| `internal/usage` | Frecency, and which result a query chose |
| `internal/presets` | presets.json: IDs, the default preset, validation, env |
| `internal/settings` | settings.json |
| `internal/shortcut` | Accelerator ⇄ glyphs (⌥⇧Space), and the recorder's key → accelerator |
| `internal/running` | Running apps (the dot under their icons) |
| `internal/uninstall` | Uninstall… without its UI (design.md 2.5c, copy.md 2.2b): which apps are protected (under /System, `com.apple.`, Gocast), finding Mole (login shell PATH, then Homebrew's paths, `mo --version` says "Mole version"), parsing `mo uninstall --list`, the name Mole takes for one app alone (`Arg`), and the quoted command. `GOCAST_MOLE=off` makes Gocast act as if Mole were not installed (the Trash path); `GOCAST_MOLE=dry-run` has the tab run `mo uninstall --dry-run`, which changes nothing. Never try either on a real app: use a fake bundle under an isolated `HOME`'s `Applications` |
| `internal/keepawake` | Keep Awake without its UI, which is `internal/app/keepawake.go` (design.md 2.10, copy.md 18): the `Keeper` (one IOKit power assertion at a time, ended by the wall clock), parsing typed lengths and times, the words for what is left. Held in the main process only, never the terminal host. The session is in `settings.json` (`keepAwake`) from its start to its stop or end, and `resumeAwake` goes on with it at launch; relaunching to update, `caffeinate` keeps the Mac awake for 20 s meanwhile (`sysAwakeBridge`). `GOCAST_REAL_ASSERTION=1 go test -run TestRealAssertion ./internal/keepawake` checks the real assertion in `pmset -g assertions` |
| `locales/` | MyGo i18n catalogs: `en` (source) and `zh-Hans`; they follow the system language |

## Data

These files are in `~/Library/Application Support/com.hugo.gocast/`:
- `presets.json`. It is edited in Settings; editing it by hand works too, and it is reloaded when the panel or Settings opens. There are no presets on first run. The first terminal is then a plain shell, with the tip that points to Settings.
- `settings.json`. It holds the shortcuts, font size and keep-terminal-on-blur, 自动检查更新 (`autoUpdate`) and the time of the last update check (`updatesCheckedAt`), 自动重新打开以更新 (`autoRelaunch`, written only when off) and the version Gocast last relaunched to by itself (`updatedTo`, until the search panel has said 已更新到), and only stores values that differ from the defaults.
- `usage.json`. Frecency.
- `rates.json`: the calculator's exchange rates. `clipboard/`: the clipboard history, its key in `keys/clipboard.key`. `Notes/`: the notes, a Markdown file each. `notes-sync.json`, `notes-kept/`, `notes-backup-<date>/`: the notes sync's (below); a dev build has the first two in its own folder.
- `rex-tabs.json`, `herdr-tabs.json`, `herdr-server.log`: what Gocast keeps of the tabs running in Rex and herdr, and the log of a herdr server.
- `command.sock`: where Gocast takes the `gocast` command's requests, while it runs.
- `terminal.sock`, `terminal-host.pid`, `terminal-host.lock`, `terminal-host.log`: the terminal host's, while it runs (the log stays). Nothing of the terminals is written to disk.

The builds with the earlier bundle ID kept them in `dev.gocast.app/`. At launch, after the single-instance lock and before anything else touches the folder, `migrateDataDir` (migrate.go) copies that folder to `com.hugo.gocast/` when the new one does not exist: modes, modification times and symbolic links kept, into `.com.hugo.gocast.migrating/` first and renamed into place when complete (a copy cut short is removed at the next launch, which copies again). The old folder is never changed. When the copy fails, Gocast logs it and starts with a new, empty folder, the old one still there.

The builds that used MyGo's updater plugin kept 自动检查更新 in the plugin's `updater.json` (`automaticChecks`, and `lastCheck`), in MyGo's `PathUserData`, which is Application Support joined with the app's *name*: `~/Library/Application Support/Gocast/updater.json`. The first launch whose `settings.json` has no `autoUpdate` reads it once (`settings.MigrateUpdater`): `automaticChecks` false turns the switch off, anything else (no file, no field, a damaged file) leaves it on, and `lastCheck` becomes `updatesCheckedAt`; then it saves `settings.json` and never reads the file again. The file itself is left as it is.

Commands run through the user's login shell, as a login and interactive shell, so their PATH applies.

## Shortcuts

| Action | Shortcut |
| --- | --- |
| Search panel | **⌘Space**; ⌥⇧Space while Spotlight has ⌘Space, or if another app has it (then ⌘⌥⇧Space if that one is taken too) |
| Floating terminal | **⌃`** (fallback ⌃⌥`) |

Both can be changed in Settings → 搜索与快捷键, and a change takes effect at once.

⌘W goes to the application menu before any window, as ⌘Q does: MyGo's File menu (`RoleFileMenu`) has Close Window (`RoleClose`, native `performClose:`), and the window's content (a surface with `keyDown:` and no `performKeyEquivalent:`) never sees the key. That item hid the floating terminal with all its tabs. Gocast's File menu has its own Close (⌘W, `closeKey` in `tray.go`): in the floating terminal it closes the tab, twice within 0.5 s hides the panel (`termPanel.closeKey`, design.md 3.5); in any other window it calls `Window.Close`, which each window's `OnClose` takes as hiding, as before. The menu can't tell a key repeating, nor which press hid the terminal: `gocast.termCloseAt` (the last ⌘W the terminal took, which hiding keeps) makes a ⌘W within 0.5 s of it do nothing elsewhere, each such press moving it on, so a quick second press or ⌘W held doesn't close the window that got the keyboard. While Settings records a shortcut, `closeKey` hands ⌘W to the recorder. With a system panel key (the folder picker) `FocusedWindow` is nil and ⌘W does nothing; it no longer cancels the panel, which would need the menu item disabled while no MyGo window is key.

### Keycap and capsule alignment (measured on 2× captures)

Each value below is the offset of the glyph's ink center from the center of its key, in DIP. Positive means low. The keys and segments themselves are exactly centered in the 36-high capsule: the box center is at 993.0 px and the capsule center at 993 px.

| Glyph | Before | After |
| --- | --- | --- |
| 12 pt in a capsule: ⌘, K | +0.75 | +0.25 |
| 12 pt in a capsule: ↵ | −0.75 | −0.25 |
| 12 pt in the ⌘K menu: ⌘, ⇧ | +0.75 | +0.25 |
| 12 pt in the ⌘K menu: C | +0.5 | 0 |
| 12 pt in the ⌘K menu: ↩ | −0.75 | −0.25 |
| 13 pt in the recorder: ⌘, ⌥, ⇧ | +0.25 | −0.25 |

The text's line box was centered, which leaves baseline glyphs low and arrows, which sit on the math axis, high. `capNudge` moves each kind by half the measured offset, and a ±0.25 DIP difference is the half pixel that rounding leaves. ⌃ and \` stay high, as in the system's menus. The capsule labels 打开 and 操作 (13 pt) sit +0.25 and +0.5 DIP low and were left as they are.

### ⌘Space and Spotlight (design.md 4.4, copy.md v1.5 4.1)

- **Check.** `shortcut.SpotlightHasCmdSpace` reads `defaults export com.apple.symbolichotkeys -` and extracts `AppleSymbolicHotKeys.64` (“Show Spotlight search”) with `plutil`. It only reads. ⌘Space counts as Spotlight's when the entry is enabled with key code 49 and the ⌘ mask (1<<20), and also when the entry is missing or can't be read, since that is the system default.
- **Why a check is needed.** Carbon's `RegisterEventHotKey`, which MyGo uses, refuses a shortcut that another app registered (its error is “may be used by another application”), but it does not refuse Spotlight's symbolic hot key, so both would open. Each launch checks again: while Spotlight has ⌘Space, ⌥⇧Space is registered instead, and the row says 「⌘Space 被聚焦搜索占用」.
- **First launch** (`spotlightChecked` not yet in settings.json): if Spotlight has ⌘Space, Settings opens on 快捷键 with the notice at the top, instead of the search panel. Later launches don't open it.
  - 「打开系统设置」 opens `x-apple.systempreferences:com.apple.preference.keyboard?Shortcuts`. The Keyboard extension allows the URL scheme and maps that legacy ID; whether it lands on the Shortcuts sheet itself has not been checked.
  - Each time Gocast becomes active (`App.OnDidBecomeActive`) it checks again. If ⌘Space is free it takes it, the notice turns into 「已改用 ⌘Space」 for 3 s and then fades out over 150 ms.
  - 「就用 ⌥⇧Space」 saves `launcherDefaultAltShiftSpace: true`. ⌥⇧Space becomes the default from then on, Reset to Default included, and the notice is not shown again.
- **Recording ⌘Space** while Spotlight has it is refused in the same way as a conflict: red border, dot and 「⌘Space 被聚焦搜索占用」.
- **Another app holding the shortcut at launch** (registration fails): ⌥⇧Space is used, and the row shows the usual conflict message.
- **Trying it** without touching the Mac's settings: set `GOCAST_SPOTLIGHT_ENTRY=/path/entry.json`, a file holding the entry as JSON, e.g. `{"enabled":true,"value":{"parameters":[32,49,1048576]}}`. Edit the file, then bring Gocast to the front again.

### Widths at 640 (design.md 2.1–2.6, 3.2)

- **Panel.** The search panel is 640 wide. The window is the panel plus its shadow margins.
- **Result rows.** A preset's subtitle is at most 40% of the 624-wide row (`listNoteMax`, 249.6) and is cut in the middle. The title shrinks first, down to 160 or to its own width if that is less (`listTitleLeast`, measured with `MeasureText`), and is cut at its end. Only after that does the subtitle shrink. The empty-query list caps the folder on the right the same way and cuts it in the middle.
- **Capsules.**
  - The actions capsule never shrinks. `actionsCapsuleWidth` measures its texts, and the notice capsule gets `noticeRoom` = window width − actions capsule − 24 and is cut at its end. The full text goes into the notice's label and tooltip. The terminal's notice capsule uses the same rule.
  - The computed width matches the laid-out width exactly: 331.19 for "Open in Floating Terminal ↩ · Actions ⌘K". Design.md estimates about 315. Each outline key is its text + 10 + a 2 border, at least 22.
- **⌘K popup.** Still 320 wide. A name grows to fill the row and is cut at its end, the keys never shrink, and the gap between name and keys is 8 + 4 = 12.
- **No-results line.** It is split around the query, using `queryMark` in the catalog string. Only the query shrinks, and the line is at most 544 (640 − 96).
- **Terminal size.**
  - Defaults are 50% wide and 60% high. Height runs 30–90. The minimum is still 640×300 px.
  - The width's least is `settings.MinTermWidth(workArea)` = max(30, ⌈640 / work-area width × 100⌉): 43 on a 1512-wide display, 30 on a 2560-wide one. The work area is that of the display the terminal is on, or of the one under the mouse when it is hidden (`termPanel.workAreaWidth`).
  - The slider's track starts at that least. The stored `terminalWidthPercent` stays as set (30 stays 30 in settings.json) and is shown and used as max(stored, least) (`Settings.TermWidthOn`), so a wider display gets it back. On a 1512-wide display, 43% is 650, not 640.
  - Dragging an edge clamps the width to the least too and saves the rounded percent.

### Right line (design.md 2.1a, measured on 2× captures)

Whatever is at the search panel's right ends on one line 20 from its right edge (`rightLine` in kit.go).

| Item | Sum | Before (ink, DIP from the edge) | After |
| --- | --- | --- | --- |
| Result row tag 应用 / App | list 8 + row 12 (`listRowPadR`) | 21.5 / 20.5 | 20.5 / 19.5 |
| Empty-query list keycaps (⌃\`, ⌘,) | the same | 20 | 20 |
| Empty-query list folder (~, a project folder) | the same | 20.5 / 21.5 | 19.5 / 20.5 |
| Capsule's last key K | inset 8 + border 1 + `capsulePadR` 3 + `segmentPadR` 8 (was 6) | 18 | 20 |
| ⌘K popup keys | inset 8 + `menuPad` 6 + `menuRowPadR` 6 (was 8; the left stays 8) | 22 | 20 |
| ⌘K popup filter field | inset 8 + `menuTextInsetR` 12 | 22 (frame) | 20 (frame) |
| Search bar spinner | the bar's right padding 20 | 19.5 | 19.5 |

Keys are boxes and end on the line exactly. Text glyphs end inside their advance (应用 and digits 1.5, App and ~ 0.5), so `listNote` reaches `noteBearing` = 1 past the row's padding; every item then ends within 0.5 of the line, in both languages. Left side, for reference: the result icons' ink at 20 from the panel's left (cell at 18), titles at 54; in the popup, the icons at 14 (ink 15), the filter text at 14, the names at 26.

Checked on captures in light mode with the query "t3" and ⌘K open, without the popup, in English, with an empty query in both languages, and on a build with the spinner forced on.

### Compact capsule (design.md 2.4, 2.6, measured on 2× captures)

With the search bar alone (66 high) the 「操作 ⌘K」 capsule is centred in it, 15 above and 15 below, with the same right margin 8, so K stays on the right line. Before, it sat at the bottom-right inset 8, as in the expanded panel, 21.5 above and 8.5 below (its box, from the panel's outer edges).
- `capsuleBottom(h)` in launcher.go takes the panel's height as drawn. At 66 it gives 14.5, counted from inside the panel's 0.5 border, which is where absolute children are placed. From 72.5 up it gives 8, so the expanded capsule is unchanged. In between it moves smoothly: as the panel grows it comes down to the bottom inset, and as it shrinks it rides the bottom edge up to the centre, with no jump.
- In compact mode the segment is no longer dimmed: ⌘K works there (it opens the suggestions). Only the no-results capsule is dimmed (design.md 2.6).
- Measured, light and dark: box edges at 30 px and 102 px of 132, so 15.0 above and 15.0 below. The light rim's outer line is 14.5 / 14.5. The segment's centre is 33.0. K's box ends 41 px from the panel's outer right edge, 20.5, which is 20.0 inside the 0.5 border, the same as before. The expanded capsule is at the same pixel rows before and after.

### Copies and names (design.md 2.3)

- `apps.Unique`: copies with one bundle ID are one app. The one kept is in /Applications or /System/Applications, else ~/Applications, else the first found.
- `apps.Places`: apps of one name (any case) with different IDs all stay. After the name, styled as a preset's subtitle (13 secondary, at most 40%, cut in the middle), each shows its bundle's file name without .app, or nothing when that is its name: Siri (`com.apple.campo`, Siri AI.app) shows 「Siri AI」, Siri (`com.apple.siri.launcher`, Siri.app) nothing. Only those whose file names collide too (any case) show their folder, as Finder names it, or the whole path if they share it. Assistive technology reads it after the name: 「Siri，Siri AI，应用」.
- On a typical Mac no bundle ID has two copies, so the list is the same before and after `Unique`; of the system's apps only the Siri AI row gets a subtitle.
- Background-only (`LSBackgroundOnly`) apps and agents (`LSUIElement`) are listed too; none is left out.

### Empty query (design.md 2.5a)

- The panel opens at 475 with one list (`suggestionRows`, suggest.go): the items opened most (at most 8, padded to 5), then Gocast's own (`gocastItems`) that are not among them. They are the search results' rows, with no titles or dividers, and ⌘K opens the chosen row's popup as for a result.
- With 「打开时只显示搜索框」 (`searchFieldOnly`) it opens at 66 (`compact`). ⌘K or ↓ expands it into that list, Esc folds it back, and typing searches.
- The panel does not take ⌘Q. Quitting happens from the row or the tray menu. AppKit offers ⌘Q to the application menu before any window, so the menu's Quit (`quitKey`, `tray.go`) does nothing while the panel shows and has the keyboard, hides the notes window while it has the keyboard, and quits otherwise.

## Verified (0.1.0, Apple silicon, zh-Hans, dev build driven by mygo-automation)

The checks below are of 0.1.0, on MyGo 0.9; no such run on 1.0 is recorded here. They were made on real window captures (the screenshots are not in the repository).

**Search panel:**
- Compact at 66. Typing expands it, and a capture taken right after the keystroke already shows the results (no blank frame).
- `wx` → 微信 first, and app rows have no subtitle.
- Preset row with `{folder} · {command}`, middle-truncated, tag 预设, primary action 在悬浮终端打开.
- ⌘K menu over the capsule, light and dark.

**Floating terminal:**
- Opening a preset from search shows the panel at the top with its command running.
- ⌘T adds a plain shell tab.
- Hiding the panel (收起) and showing it again keeps both tabs, and the shell keeps its earlier output.
- A preset whose command ends shows 命令已结束, 关闭标签 and 重新运行.
- A plain shell that exits closes its tab, as designed.

**Settings:**
- **Shortcuts:**
  - Recording saves at once, and the new shortcut takes effect.
  - Esc cancels.
  - A clash with the other row shows the red border, the dot and the message, and keeps the old shortcut.
  - 恢复默认 shows only when the value isn't the default.
- **Presets:**
  - List with the 默认 badge, and the empty state.
  - The editor's errors: empty name, and a name already used (case-insensitive).
  - Enter saves, Esc cancels.
  - Env and the default flag are saved.
  - The delete confirmation works, and Esc returns from it to the editor.
- **General:** the font stepper is saved, and open terminals change size live.
- **Other:** About reads "版本 dev" when unpackaged, and the sidebar works with ↑/↓. ⌘W hides the window, and it reopens on the last page.
- **Material:** the sidebar is on the sidebar material, confirmed in a capture of the real window.

**Design review.** On-screen region captures (`screencapture -R`) of the panel's rect over the real desktop, in light mode:
- **Glass.** The glass now has a tint, rgba(246,246,248,0.72) in light mode and rgba(28,28,30,0.72) in dark mode, so the light panel no longer turns gray.
- **应用 tag contrast** (text #5E5E63):
  - Over the real desktop: 6.1:1 on a plain row and 5.1:1 on the selected row.
  - Over a pure black backdrop (worst case): 4.6:1 plain and 3.85:1 selected. The selected row is still under 4.5 there.
- **App icons.** Cell 26, with the row's left padding 10 and a gap of 10, so the title starts at 54. A preset's square is 22, centered in the cell. The running dot is centered at row y 35.
- **Gocast mark.** `logo-template.png` drawn 20×20 (its squircle is 17 seen), in `textSecondaryOnGlass` (#505054 / #AEAEB2 measured on the captures), through a white copy of the template tinted by `ImageOptions.Tint`. In the search bar it sits half a DIP below the row's middle (`Margin(1,0,0,0)`), so its ink centre (34.0 from the panel's top) meets the 20 pt text's: caps 34.25, the Chinese placeholder 34.5.
- **⌘K menu.** Its bottom is 8 above the capsule.

The earlier checks still hold:
- Quitting ends the child processes.
- A full-screen program (e.g. an editor or a TUI) uses the full panel width.

## Deviations from design.md

1. **Terminal drop (1.5, 3.2).** AppKit keeps a window's top under the menu bar; a frameless window is a titled one underneath, so `constrainFrameRect` applies. The panel can't slide in from above the screen.
   - Showing: it fades in while dropping from 12 above its place (180 ms ease-out). It is held at the menu bar for the first frames, so only the last 8 of the 12 show (measured 33→41).
   - Hiding: it fades out while rising 8 (120 ms ease-in), no higher than the menu bar.
   - With Reduce Motion it only fades.
2. **Delete confirmation (4.4).** It is drawn inside the editor's modal, not as a `ui.AlertDialog`, in the editor's place. MyGo 1.0's AlertDialog has a destructive button (`AlertButton.Destructive`), which 0.x's had not; using it was not tried.
   - 删除 has `danger` text.
   - 取消 is focused and is the default, as for destructive choices on the Mac.
   - Esc goes back to the editor.
3. **Settings sidebar (4.2).** It is a custom list, not `ui.Sidebar`, because `SidebarItem` takes an SVG icon (`*ui.SVG`) and not SF Symbols. It keeps Sidebar's behavior: one Tab stop, ↑/↓ choose the page, and the accent-colored selection.
4. **Preset editor (4.4).** It is a `ui.Dialog` with a `ui.Form`.
5. **List bottom fade (2.3).** Not done, which design.md says is not a defect. MyGo had no mask then; 1.0 has one (`Element.Mask`), not tried here.
6. **Tray menu.** 设置… shows ⌘, on the right as well, the Mac's usual Settings shortcut; it also works in the search panel.
7. **Same-name apps (2.3; a product decision).** Not the folder first: the bundle's file name without .app, and nothing where that is the name (「Siri」 with 「Siri AI」, and plain 「Siri」). Only apps whose file names collide too get their folder, or their whole path if they share it, cut in the middle.
8. **Right line (2.1a).** The gray texts at the right (tags, folders) reach 1 past the row's 12 padding, so that their glyphs, not their advances, end on the line with the keys.

## Manual tests still needed

Automation can't cover these:
- **Global shortcuts** on a real keyboard (automation sends keys to the window, not through the system hot keys), and shortcut recording on a real keyboard.
- **IME:**
  - composing Chinese in the search field: nothing is acted on while composing, and Enter commits;
  - the candidate window position in the field and in the terminal.
- **⌘V image paste into pi** (plugins/terminal's Kitty 5522 / empty bracketed paste).
- **Tray:** clicks on the icon and menu (unreachable for automation), and the icon itself in the menu bar. System Events reaches an isolated instance's menu by its PID (`click menu bar item 1 of menu bar 2` of the process whose unix id is …), which is how 结束所有终端 and its alert were checked.
- **Folder picker** (系统选文件夹) in the preset editor.
- **System prompts:** the login-item prompt for 登录时自动启动.
- **Update check:**
  - a real update, downloaded and installed in the background, then Relaunch from the pill, the Gocast group, the tray and About;
  - relaunching by itself after two idle minutes with no window showing, and 已更新到 at the next panel show; not while the tray menu is held open, an alert (Uninstall's, a confirmed action's) waits or a note can't be written; and not in the first 30 s after the Mac wakes;
  - the tray's 检查更新… and its 重新打开以更新到 {版本} (automation can't reach the tray);
  - from 0.3.x to 0.4, and a 0.4 update whose first start fails, put back at the next launch.
- **Accessibility settings:** Reduce Transparency (the fallback to `surface`), Increase Contrast, and Reduce Motion (fades only).
- **English UI** (system language en).
- **System actions** that can't be run on the dev Mac: lock, sleep, displays off, screen saver, restart, shut down, log out, quit all, empty trash, eject, toggle appearance, hidden files (Finder relaunches). Also the Automation prompt with its text in both languages, and the refusal notice after 不允许.
- **Window actions** on real apps: apps with a minimum size (pinned to the target's top-left), apps that snap sizes (Terminal), full-screen windows, and two displays (next/previous, a window larger than the other screen).
- **Notes window cards (design.md 11.6, 11.7):**
  - with Browse Notes, the actions menu or the contents opened by a click, a click on the text only closes the card: no caret, no selection. A box under the cards covers the web view; the tests check where the page takes the pointer (`ui.Tester.WebViewAt`), not a real click into WKWebView;
  - a double click on a row of Browse Notes: the first opens the note, and the box stays a double click's time (`NSEvent.doubleClickInterval`), so the second selects no word;
  - going to another app or window closes them (`OnBlur`);
  - Browse Notes' right-click menu: automation can't choose an item of a system menu (`TestNotesBrowseRowMenu` chooses them through the tester).

## Updates (design.md 4.4, 4.5; copy.md 12)

- **No window.** `updates.go` calls `mygo.Updater.Check` and the update's `Install` itself; the updater plugin is gone, with its window, its strings and `icon/update-icon.png`. `Install` downloads, checks the signature and stages the new bundle, which a helper swaps in once Gocast exits, so a version ready runs at the next launch even without Relaunch. Relaunch is `mygo.App.Relaunch("--relaunched")`: the new Gocast sees the argument and shows nothing as it opens, as at login. A quit canceled (`OnQuitCanceled`) offers Relaunch again.
- **Timer.** With 自动检查更新 on, the next check is due at `nextCheck(last, launched, now)`: 10 s after launch, or a day after the last check (`updatesCheckedAt`, saved as each check begins) when that is later, so a relaunch doesn't check again; a last check in the future (the clock set back) counts for none. `schedule` arms one `time.AfterFunc` for it, posted to the main thread, and checks at once when it is due; it runs again after each check, as the switch changes and on `Power.OnResume` (the timer counts no time asleep). The times are compared by the clock on the wall (`Round(0)`): up to 0.4.2 they had Go's monotonic one, which stops asleep, so a laptop's next check came after a day awake. Off, nothing is armed; a check asked for (About, the tray) still checks and downloads. A check asked for while one runs joins it.
- **Ready.** The version installed shows in four places: the pill at the bottom left of the search panel (until its × for this run; a 4 s notice covers it), the Gocast group's first row 重新打开以更新到 {版本} (never chosen first, never scored, found by update/relaunch/更新/重新打开), the tray line in place of 检查更新…, and About's primary 重新打开. A check that finds the same version doesn't download it again; a newer one replaces it.
- **About.** The button (检查更新, dimmed while checking or downloading or when the build can't update; 重新打开 once ready) and a status line 32 high under it, empty or saying 正在检查… / 已是最新版本 (4 s) / 正在下载 {版本}… / {版本} 已就绪 / the failures, with 看看改了什么 linking to the website's changelog (`/zh/changelog/#v{版本}` in Chinese). A background check shows checking, downloading and ready, but not 已是最新版本 nor failures. The tray's 检查更新… opens About and checks there.
- **General.** 自动检查更新 is the second row of the first group, under 登录时自动启动, kept in `settings.json` (`autoUpdate`, on by default). Off, a version downloaded stays ready. 自动重新打开以更新 is the row under it (`autoRelaunch`, on by default), `Disabled` (MyGo's dimming, no clicks, value kept) while 自动检查更新 is off or the build can't update itself (`updateService.enabled`).
- **Relaunching by itself.** With both switches on and a version ready, `armAuto` arms a timer (`after`, 30 s) whose `tryAuto` relaunches only when no check or download runs, nothing `disturbs` and `sysIdleTime` (`idle_darwin.go`: `CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType)` through purego `Dlsym` + `RegisterFunc`, no permission; 0, never idle, if CoreGraphics can't be loaded or the value is NaN, infinite or absurd) is at least 2 minutes; else it arms again, with no deadline. `GOCAST_UPDATE_IDLE=5s` (`autoWaits`) shortens both times, never lengthens them: for the checks before a release (RELEASING.md), from 0.6.1 on. `disturbs` is any of:
  - `sysWindowShowing` (`gocast.windowShowing`): the launcher's `shown` or window visible, which covers the clipboard view; Settings' window visible; the notes' and the floating terminal's `shown` or window visible.
  - `sysModal` (`systemModal`): `CFRunLoopCopyCurrentMode(CFRunLoopGetMain())` is not `kCFRunLoopDefaultMode`. MyGo posts to the main thread through a run loop source in the common modes, so `tryAuto` still runs while a parentless `Dialog.Message`/`Open` is app-modal (`NSModalPanelRunLoopMode`; `Relaunch` would `abortModal` it, answering Cancel for the user) or a menu, the tray's, tracks (`NSEventTrackingRunLoopMode`). Not `App.IsActive`: an accessory app can stay active with no window, which would stop it relaunching for good.
  - A note not written (`notes.unsaved()`): quitting would ask 仍要退出, unprompted.

  No timer while a switch is off, nothing is ready or it relaunches; switching on re-arms it, as does a version becoming ready. Each timer carries `autoGen`, so one stopped after it fired, its post queued, does nothing. As the Mac wakes (`Power.OnResume`, or `sleptSince`: the wall clock ran ahead of the monotonic one since the timer was armed, which also catches a dark wake that sends no wake notification) it re-arms for a fresh 30 s and looks at the idle time again; a locked screen does not wait. Relaunching stops the next check's timer, and `schedule`/`check` do nothing until the quit is canceled, which re-arms both. Before `sysRelaunch` it saves `updatedTo`. `mygo.App.Relaunch` runs the normal quit sequence (`OnBeforeQuit`), so the notes are written as on Quit; the floating terminal's programs live in the terminal host and go on. A quit canceled clears `updatedTo` and waits `autoRetry` (10 min) before it may try again. A relaunch chosen (pill, row, tray, About) writes nothing.
- **已更新到.** At launch `takeUpdated` keeps `updatedTo` for the search panel if it is the running version (both through `plainVersion`: no leading `v`, no `+build`), else clears it silently (the update didn't take). The panel says it through `sayAction` (the 已拷贝 capsule: `checkmark.circle` in `textOnGlass`, text in `text`, 4 s, announced) from `filter` (as it shows, expands or the query changes), not from the view, once the panel is taller than the bar (`targetHeight() > barHeight`): not in the clipboard view, with the search field alone only once expanded, and not over a notice showing, which keeps it for later. It clears `updatedTo` and saves through `win.Update`, outside the frame (`filter` may run as one builds).
- **Tests.** `updates_test.go`, over `fakeUpdater` (helpers_test.go): fake checks, installs, relaunch, clock and timers, idle time (`f.idle`), windows showing (`f.showing`) and an alert or menu open (`f.modal`); `TestMain` makes the real updater unreachable.
- **What About says when 检查更新 is pressed:**
  - `go run` / `go build` (dev): the button is dimmed and the line says 开发版本不会自己更新。 (en: Development builds don’t update themselves.); a bundle that can't update itself says Gocast 没法在当前位置自己更新…
  - `mygo build`, with the feed: it checks `https://github.com/xcc3641/gocast/releases/latest/download/update-darwin-arm64.json`. When that fails it is logged as `updates: …`, and the line says 现在检查不了更新，稍后会自动再试。
- **Feed.** mygo.config.ts has `updates: { publicKey: "7xqUsSnSTZgGQ69hBuh+pm1jexm7Z3Ngl0lQ17EKPRQ=", github: "xcc3641/gocast" }`. The repository must stay public, with releases tagged `v0.1.0` …. A GitHub prerelease is never the latest release, so installed apps don't get one: Gocast doesn't call `Updater.SetPrereleases`. `mygo build` needs no key: without one it builds the app and the disk image and skips the update files.
- **The first start after an update**, and putting the previous version back: see "MyGo 1.0 basics".
- **Releasing.** The update signing key and the release steps are in RELEASING.md.

## The terminal host (design.md 3.6, 5; copy.md 13)

The floating terminal's programs run in a process of their own, so they go on while Gocast quits, crashes or updates; Gocast shows them again when it starts.

- **Process.** The same executable, started as `Gocast --terminal-host <folder>` (`app.Run` branches on it before anything else: no NSApplication, no single-instance lock, no menu bar icon). Gocast starts it with the first terminal (`termhost.Ensure`): with `posix_spawn` (`startDetached`), in a session of its own, cwd `/`, output to `terminal-host.log`, Gocast's environment without `MYGO_AUTOMATION`, and none of Gocast's descriptors (`POSIX_SPAWN_CLOEXEC_DEFAULT`: Go's fork and exec pass on every one without close-on-exec, which the frameworks open all the time). No LaunchAgent, no login item. It first marks close-on-exec the descriptors that lack it (`noInherit`), for its programs not to get them, and never closes one: the process's own threads hold some by then (on MyGo before 1.0, Metal opened its shader cache with `fopen` as package init compiled `plugins/glass`'s shader; 1.0 compiles it at first use) and close them later themselves. The host used to close them; that close then hit the number's next owner (the socket, the lock, the runtime's signal pipe), and Gocast found the host gone (`connection refused`, while it ran on with its terminals) or the host crashed (`fatal error: signal_recv: inconsistent state`). It takes SIGHUP and SIGPIPE itself (`hostSignals`): never `signal.Ignore` them, as exec keeps a signal ignored and every shell and program would then ignore the hangup (a tab closed would end none of its background jobs). A `flock` on `terminal-host.lock` keeps it to one per folder; a host started while the one before is still ending its terminals waits for its lock (`lockWait`, 7.5 s). It exits 10 s after its last terminal ends, and right after 结束所有终端; from the moment it decides to, it takes no new terminal (the client sees it lost and starts another) and closes its socket. An update moves the bundle and deletes it; the host keeps running from the deleted files, and the next Gocast connects to it (its new tabs go there too, until it exits).
- **Folder and socket.** The installed Gocast (identifier `com.hugo.gocast`, a release build: `sysBundleID`, `sysDevBuild`) uses the data folder itself. Any other build shares the data folder but never the terminals: `go run`/`go build` use `dev-terminals/unbundled/`, `mygo dev` `dev-terminals/com.hugo.gocast.dev-dev/`, a debug build `dev-terminals/com.hugo.gocast-dev/` (`termHostDir`). The socket is `<folder>/terminal.sock` (0600); a path of 100 bytes or more goes to `$TMPDIR/gocast-<uid>/t-<hash>.sock`, in a folder Gocast makes 0700 and refuses unless it is the user's, not a link and closed to others. The client dials only a socket the user owns.
- **Protocol** (`internal/termhost/protocol.go`). A type byte, a uint32 length, the payload; requests and replies in JSON. Hello (proto 1, build, pid, capabilities), list, create, close, close all, set meta, set active, attach. An attached connection is a tab's stream: the host sends Mirror frames (`plugins/terminal`'s `NewMirror`) with the size they were made at, which resizes the tab's terminal first (`ResizeByConn`), then an exit; the tab sends input, its size, its colors, pastes with every format (5522), clears and whether it shows. Version 1 only grows: new requests come with a capability, so an older host still running its terminals keeps working with a newer Gocast.
- **Frames.** A terminal no view shows has no change notification, so the host polls each stream's Mirror: 2 ms after input, 8 ms after a frame, backing off to 250 ms while the tab shows and 1 s while it doesn't. Measured with 5 idle shells (packaged build, Apple silicon, `ps` CPU time over 30 s): host 0.43 % and Gocast 0.56 % with the panel showing; host 0.33 % and Gocast 0.03 % hidden; host 0 % with Gocast quit.
- **Gocast's side.** A tab's terminal is made at once with a `hostConn` as its `Conn`, which holds the input, size and colors until the host started the terminal and attached it (`termPanel.connect` → `termHost.open`, on the request goroutine). Only the start is tried again with a host started anew; a stream that can't be opened closes the terminal started for it. No host could start: the tab runs in Gocast as before (and ends as Gocast quits). The requests go through `requestQueue`, which never blocks the main thread however long a host takes to answer; set-active and a tab's set-meta replace their own still waiting. Each tab keeps its preset, folder, font size and whether it is plain now with its terminal (`tabMeta`), and the active tab; `restore()` lists them (without starting a host), and the panel's next show attaches them. Quit leaves the host's terminals running.
- **Split panes** (design.md 3.5b, `internal/app/termsplit.go`). A tab is a binary tree of panes, each pane a terminal of the host's like a tab's. The host knows nothing of tabs: it keeps each terminal's meta as opaque bytes and hands it back as it got it, so the tree goes in the meta of each of the tab's terminals (`tabMeta.Tab`, a key the tab's panes share, and `tabMeta.Split`: the tree by terminal ids, each split's direction and ratio, the pane focused, and a revision; `tabMeta.Seq` orders the tabs). No protocol change, no capability: a host from before splits (0.3.3) keeps and returns it all, and a Gocast from before splits ignores the fields and shows each pane as a tab of its own. On restore (`restoredTabs`) the terminals sharing a key make one tab, laid out by the tree with the highest revision; ids the host no longer has drop out (their siblings take the room), terminals no tree places split the tab to the right, and meta without a key is a tab of one pane, as before. Every change of the tree (split, close, focus, a divider's drag let go) saves the meta of all the tab's panes. While a divider is dragged the panes' `hostConn`s hold their sizes (`hold`), and the host hears each pane's last size once as it lets go, so programs redraw once.
- **A stream lost** (its connection broke, or brought something that is no frame) while Gocast shows the tab: Gocast asks the host whether it still has the terminal (`termHost.has`); if so, the tab attaches to it again, as it was. Else the host went away: the tab keeps what it showed (`Terminal.History`), with copy.md 13's dim line under it, over a new shell in its folder, a plain terminal, in a new host. At launch, no host means no tabs.
- **Uninstall.** A packaged host looks for its bundle's `Contents/Info.plist` every 30 s (not when it runs from `/Volumes/` or translocated). When it is missing, Spotlight is asked for bundles of the same identifier (`mdfind kMDItemCFBundleIdentifier`): one with an Info.plist outside the Trash, a disk image and translocation means Gocast moved, and the host follows it; Spotlight failing counts as there. Missing at two looks at least 60 s apart, with no Gocast connected, the host ends its terminals and exits. An update's swap takes a moment and never meets two looks. `install.sh --uninstall` sends SIGTERM to the PID in `terminal-host.pid` only when that process's command line ends with `/Contents/MacOS/Gocast --terminal-host <the data folder>` (that function is added to the script `mygo build` writes: keep it when copying a new one, RELEASING.md).
- **Trying it in isolation** (never with the installed Gocast's data, never `pkill gocast`, which would end its host too): build with `go build -o <dir>/gocast .`, run it with its own `HOME` and `TMPDIR` (`env -i HOME=… TMPDIR=… MYGO_AUTOMATION=… <dir>/gocast`), open terminals, then quit it (SIGTERM), `kill -9` it, or `kill -9` the PID in `<HOME>/Library/Application Support/com.hugo.gocast/dev-terminals/unbundled/terminal-host.pid` (the host lost), and start it again. Stop the host through that PID file only. A packaged build (`mygo build -debug -sign - -skip-dmg`, which keeps automation) runs in `dev-terminals/com.hugo.gocast-dev/`; for the uninstall check, give the copy an identifier of its own in its Info.plist (and re-sign it), else Spotlight finds the installed Gocast and the host never decides it is gone, and remove it with `rm -rf` (a folder outside `~/.Trash` that Spotlight indexes counts as moved).
- **Tests.** `internal/termhost/host_test.go` (a host in the test, real terminals running `/bin/sh` or perl, skipped without libghostty-vt; they wait on what the stream and the host tell, never on time) and `internal/app/termhost_test.go`; `TestMain` makes the host unreachable (`sysTermHost`), so the app's tests run their terminals in Gocast. The sockets of `TestDial` are in `os.MkdirTemp` folders: `t.TempDir()`'s paths are too long for one.

## The gocast command (copy.md 26)

`gocast` in a terminal is the app's own executable, run through a link of that name. It parses its arguments, asks the running Gocast over a Unix socket and prints the answer; it never touches the notes' files and starts no UI. A note still in iCloud alone is not there yet, so copy.md 26's text for one downloading is not used.

- **Which process.** `app.Run` branches first of all on `cli.Invoked`: the path it was run by is named `gocast` and is a symlink. The name alone is not enough, as `go build` names its executable `gocast`. The bundle has the link at `Contents/Resources/bin/gocast` (from `resources/darwin/bin/`); Settings (`internal/cliinstall`) and Homebrew's cask link to that one. Gocast's own terminals have that folder last on their PATH (`withCommand`), so there the command works without installing it.
- **Socket.** `command.sock` in the data folder (0600, the folder 0700), or `/tmp/gocast-<uid>/c-<hash>.sock` when that path would be too long for a socket. Both sides check that the other process is the same user's (`LOCAL_PEERCRED`). Builds other than the installed Gocast use `dev-terminals/<id>/`, as their terminal hosts do (`instanceDir`), so a development build never answers for the installed one.
- **Protocol** (`internal/cli/proto.go`). One JSON request and one JSON reply on each connection, each with `protocol` (1) and `version`. Another protocol means one of the two was updated: nothing is carried out, and the command says to relaunch Gocast. The reply has Gocast's language (`locale`), which the command then speaks.
- **Opening Gocast.** With none running, the command runs `open -g <bundle> --args --opened-by-command`, without its own environment, which `open` would pass on: Gocast starts with nothing shown. One command at a time opens it: it locks the folder the data folder goes in, which is there before Gocast first runs, and looks for Gocast once more with the lock, as opened twice it shows the search panel. It waits 15 s for the socket. A Gocast that has run for over 20 s and takes no command for 3 s is one from before the command, updated on the disk only. As Gocast relaunches it leaves the socket, just touched, and commands wait 10 s for it to be back before they open it themselves.
- **The notes window as Gocast opens.** `note open` that opens Gocast itself comes before the notes page is loaded, which takes 1 to 4 s after a start on GitHub's Macs. Shown then, the window is empty and what is typed goes nowhere. It looks like a focus fault (a click seems to cure it), but only because the page is there by then. So the window waits for its page (`showSoon`), 10 s at most (`pageWait`); 3 s was too short for a slow Mac.
- **Waits.** The main thread has 8 s to begin what a request asks, else it is given up and never done later; the command waits 10 s for the answer. Gocast sends `begun` just before it does anything: a request that got no `begun` is sent again, one that did only when it reads, as an append may have been done. A line for a note the page doesn't take (an input method composes) is given up after 6 s (`appendWait`).
- **Installing.** `cliinstall.New(bundle)`: `State`, `Install` and `Remove`, which wait for the user, so not on the main thread. Only a link to a Gocast.app's command is ever replaced or removed. `/usr/local/bin` is root's on most Macs: `osascript` then runs a small script as an administrator, which checks again what is there. Homebrew's link is one in `/opt/homebrew/bin`, or in `/usr/local/bin` when `/usr/local/Caskroom/gocast` exists. `install.sh --uninstall` removes the link when it can (`remove_command`, added by hand, RELEASING.md).
- **Trying it in isolation.** Only with a `HOME` of its own: the command then talks to the Gocast started with that `HOME`, and opens none (`cli.OwnHome`). With your own `HOME`, only `--version` and `help` don't reach your data. An unbundled build: `ln -s <dir>/gocast <dir>/bin/gocast` and run the link.
- **Tests.** `internal/cli` (a clock of their own for the waits), `internal/cliinstall` (temporary folders, the administrator's script run by `sh`) and `internal/app/remote_test.go`, where the test binary, run through a link named `gocast`, is the command.

## The notes sync (design.md 11.14, copy.md 25)

Package `internal/notesync` keeps the notes' folder the same as `iCloud Drive/Gocast`, a plain folder the user sees in Finder and Files: there is no iCloud entitlement, no container and no server. `const syncShips` (`internal/app/notesync.go`) has it in the build.

- **Never lose a text.** Every note has a record in `notes-sync.json` (this Mac's alone): the sum of the text both sides had last (`Base`), of the text written and not known to be sent yet (`Sent`), of the file in iCloud Drive (`Sum`, with its size and time) of the last texts the one here was made from (`Past`) and, by the start of their sums, of all it had (`Seen`: one of them come again with an older time is no change). A side is changed when its sum is not the base; changed on both, both texts are kept, the older as another note (`notes.CopyID`: made of the note's name and the text, so that every Mac makes the same one); while the note is being written, and 30 s after, both wait, for one copy and not one for each text typed. Times are compared by the second, which is all some Macs know of them, then the sums. Every write and removal says what the file was and does nothing when it is another by then.
- **The texts kept on this Mac** (`kept.go`). iCloud may put a text typed here aside, make another the current one, and lose the first with the file before it says there was a conflict. So before the sync writes over a note's text, moves it to the Trash or merges it, the text goes into `notes-kept/` beside the state (0700, a 0600 file each, named by its sum), on the disk with the state before anything else happens; when that fails, the change does not happen. Texts read in iCloud Drive that have to wait at the end of a pass are kept as well. So is what `write` is about to write over in iCloud Drive, unless the text here plainly was made from it. A note deleted here stays in iCloud Drive while iCloud has another text of it put aside that is not downloaded yet. They go after 30 days, looked for every hour, with the sync off too.
  - *How many.* Every text that gives way is kept, whatever the difference: nothing judges whether it lost anything. Only of a note with more than 50 (`keptOfEach`) do the oldest go early whose next one has all that is in them, line by line, in order and as indented (`within`, `Next`): a note written on elsewhere for hours. One with something the next has not stays its 30 days, so there is no limit to how many. `clockGoes` has the 30 days not end by a clock set wrong for a moment.
  - *Into the Trash.* `Came`, in a note's record, are the lines that came from elsewhere: all others were typed here. `Lost`, of a text kept, are those typed here that what took its place did not have. A note gone from both sides, its lines in `Lost` that are in no note, nor in the text the note went to the Trash with, go to the Trash beside it, in one file however many texts they were in (`trashLost`, `gather`): the text with most of them whole, the lines of the others below, each part with its date (`replacedNote`, copy.md 25.8). The note itself is in the Trash as it was, and the texts kept stay as they are. Lines are compared without what stands before them, so a task ticked or a line written on is no loss; a line typed here and changed elsewhere is. The file goes there from the notes' folder, for Put Back to make a note of it. Each step is in the state (`Made`, `As`, `Placed`): once only, wherever Gocast quits. That goes for a note deleted in Gocast here too, however long after, and with the sync off or signed out (`trashDeleted`).
- **Before the first pass** on a Mac with no state (`backup.go`), the whole notes' folder is copied beside it as `notes-backup-<date>` (`-2` if there is one). Without a copy the sync does not begin (`Failed`, tried again). The copies this build made (`Backups` in its state; another build has its own beside them) go 30 days after the notes were first all the same here and in iCloud (`Whole`, `purge`), the sync off or on; never before that. Turning the sync off and on makes no other; losing the state does, and then the older copy stays.
- **A pass** (`sync.go`) looks at both sides once and does what each note needs; whatever changes meanwhile is the next pass's. A file that can't be read or sent is an error of its own: the other notes go on, and the state is `Failed` for as long as it lasts (a file iCloud does not take, after a minute). Notes go by `key`, their name composed and without capitals, as the disk has it. `loop.go` makes them: as either folder changes (`fswatch`), every 1 to 15 s while something is under way, else every 10 minutes.
- **Deletions.** Each Mac has a file of its own in `.gocast/`: the notes deleted on it, with the texts they had, its pins, and the copies it kept. A note gone from the folder and recorded there with the text it has is moved to the Trash on the others; recorded with other texts alone, it was changed meanwhile, and is sent back. A note back on the Mac that deleted it keeps its record, marked `Back` with the text it came with, for the others to tell a new note from a change of theirs. What is deleted in Gocast is noted at once in `notes-sync.json.deleted`, for when it quits or the sync is off.
- **Gone from the notes' folder** and not deleted in Gocast (in Finder, or the folder is an older one, brought back), a note goes from iCloud Drive after 20 s, its text kept and put into the Trash first. An older text brought back in a note's file stays in the note, the newer one as another note. That it is older is known where the note had it here (`Seen`, the last 200); of any other file dated before the last text sent, the text it is sent over in iCloud Drive is in `notes-kept/`, and so is any text that came from elsewhere (`Theirs`), whatever is written over it here. A file the sync never saw, with a later date, put over a text typed on this Mac can't be told from a text written: that one is replaced, as it is without the sync. An empty file here gets iCloud's text again, unless it was emptied in the window.
- **Gone with no record** for 20 s, one or two notes are taken as deleted by hand in Finder; many (`many`), at once or within 10 minutes, or the whole folder pause the sync (`Missing`) until the user says which. Trash Too leaves those edited since. As the record may come late, such a note is kept in the state for 30 days (`Doubts`), and put back if a Mac then says it deleted another text. A Mac's file that is listed and not downloaded is waited for, 2 minutes at most.
- **The first time**, notes of one text on both sides under two names become one; for 2 minutes after, as another Mac may begin as well. The folder is made in iCloud Drive only after 10 s without one, and with a network, for there not to be two.
- **"… 2.md"**: such a file is merged into the note it is named after only when iCloud named it so: in the first 2 minutes, or when this Mac wrote its text as that note and it never was sent. Any other is a note of its own (a duplicate made in Files).
- **Clocks.** A text written over one with a later time gets that time and a second, for every Mac to take it for the newer.
- **Another Apple Account** (`ubiquityIdentityToken`, kept in the state and compared by `isEqual:`) whose folder lacks any of the notes pauses the sync as `Missing`.
- **Said to be synced** only when iCloud says each file is sent (`NSMetadataQuery` is not used: URL resource values are). Right after a write iCloud may still speak of the text before (`settleFor`).
- **iCloud Drive** (`icloud_darwin.go`) through purego: `NSFileCoordinator` for each write, `NSFileVersion` for what iCloud put aside in a conflict. A file not downloaded is never read, as that waits for the network: `Fetch` asks for it. One taken off the Mac to save room is known by its size and time and stays there; one written in the last 10 minutes is looked at again, as those may be the same for two texts. On macOS 13 the file that stands in for it tells its size alone, so it is downloaded again once each time it is taken off. A file iCloud has a newer text of (`Stale`, the downloading status Downloaded) counts as not downloaded, and is neither written over nor removed. A version put aside that has a place but no file there is waited for. The system may ask the user for permission at the first look, and blocks the call meanwhile: only the sync's goroutine calls it. A Gocast that could read it may stop being able to, if the user takes its permission back in System Settings: that is `Lost`, not `NoPermission`, and has a button that relaunches Gocast (`reopenToRead`). (0.6.2 came of a Mac that was thought to have lost it for no reason; it was another Mac of the user's, which never had it.) Refused, the system asks no more: Allow Access… (`syncask.go`) has Gocast's own answer forgotten with `tccutil reset FileProviderDomain com.hugo.gocast`, which needs no password, and opens Gocast again: a process once refused stays so, and is not asked about, even with the answer forgotten (tried on macOS 26 with an app of its own id, which has to be where Launch Services knows it, not in /tmp). If the page then hears no within a second, no one was asked, and it offers System Settings; the log has what the system answered (`StopText`).
- **The window** never waits for the sync. What is typed and not saved stays: a note that changed on the disk under it is merged or kept twice as it is saved (`notelocal.go`). The page has 5 s to answer a text it is offered (`offerText`); each offer has a base of its own, so that one taken late, or an edit made from it, is still known for what it is. `syncrun.go` starts it all; `syncpace.go` and `syncshow.go` say how it stands.
- **Tests.** `go test ./...` runs a tenth of the random scenes; `GOCAST_SYNC_ALL=1` runs all of them, as is done after a change of the sync. `sim_test.go` has several Macs and a simulated iCloud (late, out of order, conflicts, evicted files, clocks apart) and does random things on them; `GOCAST_SYNC_SEEDS=1000-4000 go test -run 'AnyOrder$' ./internal/notesync` runs more of them, in some minutes. `order_test.go` adds an iPhone, the folder gone and back, signing out, errors, deletions that win and more: `GOCAST_SYNC_MORE=0-3000 GOCAST_SYNC_MAY=iPhone,vanish go test -run AnyOrderAndMore ./internal/notesync`, with what may happen named as in `may`. `-v` prints where the texts were found at the end: each must be in a note, a Trash or the texts kept on the Mac it was typed on, and only a text from the iPhone that no Mac ever read may be nowhere. `asideGone` deletes files just after a conflict. `kept_test.go` has the rules of the texts kept, `edges_test.go` the single cases, `third_test.go` and `third_more_test.go` what the third review found (`GOCAST_SYNC_THIRD` and `GOCAST_SYNC_OWN` are the seeds of its random runs, where notes are rewritten and a text must be in the Trash of its own Mac), `quit_test.go` quits at every step of them. With the app itself: `GOCAST_ICLOUD=<folder>` has a plain folder in place of iCloud Drive, with a `HOME` of its own.

Known limits:
- A text from an iPhone is nowhere if, between two looks of this Mac's Gocast (it being off, most likely), another program puts a file over it here and a device that never had it replaces it in iCloud without a conflict.
- A text written on an iPhone, or by anything but Gocast, and lost in iCloud before a Mac's Gocast read it is nowhere: iCloud keeps one text of a file, and the versions it puts aside go with the file.
- One that a Mac did read before it was lost is only in `notes-kept/` there, not in the Trash, as it was not typed on it.
- A text typed here that gave way to another in a note that is still there, iCloud never telling of a conflict, is only in `notes-kept/` until the note is deleted, and gone after 30 days. Nothing tells the user.
- With the clock a year or more behind and then set right, a text kept meanwhile, or the copy made before the first pass, counts as that old and goes about a day later, not after 30 (`TestFourthClockBehind`, skipped).
- After 30 days, or with `notes-sync.json` lost, nothing goes from `notes-kept/` to the Trash any more; with the state lost the files still stay their 30 days.
- A note deleted in Finder is in the Trash twice: Gocast can't look there, and does not know that Finder put it there.
- A line lost that is in another note, though by chance ("yes"), counts as there: it does not go to the Trash.
- A text deleted, its Trash emptied, may be in `notes-kept/` for up to 30 days, and in `notes-backup-<date>` until 30 days after all notes were first in iCloud.

## System and window actions (design.md 2.9, 4.4; copy.md 15)

46 search rows: 24 system actions and 22 window actions, in `sysact.Actions` (copy.md's order, which Settings › 搜索与快捷键 keeps). Item IDs are `action:<id>` (usage.json scores them like apps); hotkeys are in `settings.json` under `actionHotkeys`, none by default.

- **Search.** Each row is found by its name in both languages (pinyin too) and `sysact.Aliases`. The score is the kind of match (`search.Kind`, design.md 2.9): prefix; the name spelled by its words or syllables, from the first one or a later one alike (`RankTokens` and `RankWord` are one kind); contains; letters in order. Then frecency, then `search.Item.Tier`: apps, presets and Gocast's items 0, system 1, window 2. Actions tied there keep copy.md 15's table order (「三分之」: 左、中间、右、左二、右二); no split by title length or by which name matched. Apps tied there still go first-word match before later-word match, then title over other names, then shorter title, as before. The one change for apps: a first-word match no longer beats a more-used later-word match. Pinyin, for apps and actions alike: a Chinese character before the end of the query must be typed as its whole syllable or its initial ("weix" and "wx" find 微信, "sanf" and "sf" find 左三分之一). Only the last syllable can be cut short. Before, "saf" matched 左三分之一 as "sa" (from san) plus "f" (from fen), so the five thirds showed under Safari. English names still match by letters in order ("saf" finds Sleep Displays' alias "display off"), below the apps.
- **Running** (`gocast.runAction`): as design.md 2.9's table. Finder/System Events calls (`sysBackground`) run off the main thread. A hotkey runs the same code, with no notice; the five confirmations still ask (`confirmAction`: `mygo.Dialog.Message`, Cancel default, the action red). An Automation refusal (-1743, `sysact.AutomationError`) shows a notice with 打开系统设置 and ×, which stays until closed; other failures only go to the log.
- **Window target.** From the panel: the app in front when the panel showed (`launcher.target`, its PID); from a hotkey: the app in front now, or the panel's target while it shows. `Arranger` sets the frame through AX (size, position, size), inside the screen's visible frame (MyGo's `WorkArea`, top-left coordinates like AX). It remembers the first frame of each window it moved (64 at most) for Restore, until the user moves the window.
- **Permissions.** Window actions (and ⌃⌘Q for Lock Screen) need Accessibility, the one the clipboard uses. Without it, the banner shows over the list; from a hotkey the panel opens empty to show it. It is checked again on each show, then 现在可以摆放窗口了 shows for 3 s. Without Accessibility, Lock Screen falls back to `pmset displaysleepnow`. Restart, shut down, log out, appearance, quit all (System Events), and the Trash, eject and hidden files (Finder) ask the system's Automation prompt once. That needs `com.apple.security.automation.apple-events` in `entitlements.plist` and `NSAppleEventsUsageDescription` (mygo.config.ts; the Chinese text is in `resources/darwin/zh-Hans.lproj/InfoPlist.strings`). The volume uses Core Audio and needs no permission.
- **Tests.** `internal/sysact/sysact_test.go` covers the geometry and Arranger on fake windows. `internal/app/actions_test.go` covers running, the confirmations, arranging and the hotkeys, over `fakeSystem` / `fakeWindows`. `TestMain` puts fakes in place, so no test can lock, sleep, restart, change the volume or move a window.
- **Settings › 搜索与快捷键.** The actions are the group 系统与窗口 of the list; the filter over it is 全部 / 已设快捷键 / 已隐藏. The filter is built in `segmentTheme`, the window's theme with `Spacing` 2.4 instead of 4, which pads each label 7 pt per side instead of 12 and leaves the search field its 200 pt (design.md 4.4) in English too. MyGo cuts an input's placeholder off with no ellipsis, so each must fit whole: in Settings they are "Search apps or presets" (140.1 pt at 13 pt) and 搜索应用、预设或系统操作 (155.0 pt), and 32 pt of the field go to the padding and the magnifying glass. The longer "Search apps, presets or actions" (191.5 pt) stays in the search panel. No test checks this: measure again after changing a text.
- **Dry run.** `GOCAST_ACTIONS_DRY=1` swaps the system actions for `sysact.DryRun`: it only logs `sysact (dry run): …`, the volume reads 50 %, and the Trash is never empty. Rows, confirmations and notices behave as usual and the Mac stays as it is. At start it logs `system actions: dry run`. Window actions are not covered and stay real. The captures of the five confirmations were made this way. Each run had its own `HOME` and `TMPDIR`. `GOCAST_CLIPBOARD_DIR` plus `GOCAST_CLIPBOARD_SEED=0` gave it an in-memory pasteboard, so the real one was never touched. For each confirmation: mygo-automation checked the panel's field had focus, filled in the name, checked that the action's row was chosen, and sent Return. The alert was then captured with `screencapture -o -l <its window>`, and the instance quit with SIGTERM while the alert was still up, so nothing was answered. In window captures a light alert looks gray, because its material has nothing behind it. An unbundled build shows a folder icon where a packaged build shows Gocast's.

### The 24 system actions: how each one works

| # | Action | Mechanism | Permission |
|---|---|---|---|
| 1 | Lock Screen | With Accessibility: posts ⌃⌘Q (`CGEventCreateKeyboardEvent` + `CGEventPost` to the HID tap), the system's own shortcut. Without it: `pmset displaysleepnow`, which locks only when "require password immediately" is on (the default) | Accessibility (falls back without it) |
| 2 | Sleep | `/usr/bin/pmset sleepnow` | none |
| 3 | Sleep Displays | `/usr/bin/pmset displaysleepnow` | none |
| 4 | Start Screen Saver | `/usr/bin/open -a ScreenSaverEngine` | none |
| 5 | Restart | `osascript`: `tell application "System Events" to restart` (asks apps politely, like the Apple menu without its dialog). Gocast asks first | Automation › System Events |
| 6 | Shut Down | Same, `… to shut down`. Asks first | Automation › System Events |
| 7 | Log Out | Same, `… to log out`. Asks first | Automation › System Events |
| 8 | Toggle Mute | Core Audio `AudioObjectSet/GetPropertyData`, `kAudioDevicePropertyMute` (output scope) on the default output device | none |
| 9–10 | Volume Up / Down | `AudioHardwareServiceGet/SetPropertyData` with `kAudioHardwareServiceDeviceProperty_VirtualMainVolume`, one of 16 steps like the volume keys (`StepVolume`) | none |
| 11–15 | Volume 0 / 25 / 50 / 75 / 100 % | Same property, set to that level | none |
| 16 | Toggle Appearance | `osascript`: System Events' `appearance preferences`, `set dark mode to not dark mode` | Automation › System Events |
| 17 | Show Desktop | Runs `Mission Control.app/Contents/MacOS/Mission Control 1`, the same as F11; run again to bring windows back | none |
| 18 | Hide Others | `NSWorkspace.runningApplications`: `hide` on each regular app except the target's pid (from a hotkey with no target, the frontmost app) and Gocast | none |
| 19 | Unhide All | Same list, `unhide` on each hidden one | none |
| 20 | Quit All | Same list, without Finder and Gocast: `terminate` (like ⌘Q; apps with unsaved documents ask). Asks first. System Events is not used | none |
| 21 | Open Trash | `/usr/bin/open ~/.Trash` (Finder opens it) | none |
| 22 | Empty Trash | Finder `count of items of trash` first: when 0, a notice and no confirmation. Otherwise asks, then Finder `empty trash` | Automation › Finder |
| 23 | Eject All | Finder script: `eject` each `disk whose ejectable is true`, counting the ones ejected and naming the ones in use for the notice | Automation › Finder |
| 24 | Toggle Hidden Files | `defaults write com.apple.finder AppleShowAllFiles -bool …` (flipped from `defaults read`), Finder `quit`, wait up to 3 s, then `open -g -b com.apple.finder` | Automation › Finder (for the quit) |

All `osascript` runs have a 30 s limit and run off the main thread (`sysBackground`). Error −1743 becomes `sysact.AutomationError`, shown as the notice with 打开系统设置. The commands use absolute paths, so there are no PATH lookups.

### Window actions measured (2026-11-14, one display)

`_probe/winaccept` (not committed, and outside `./...`) opens a 700×500 window of its own and runs the 22 actions through `sysact.Arranger` on it. No other app's window is touched and no input is sent. Expected frames are computed independently in the probe from the main screen's visible frame (0, 33, 1512, 949, top-left coordinates). Two runs:

- **Accessibility, no grant.** Built as `winaccept.app` (an identifier of its own, ad-hoc signed) and opened with `open -n`, so it is its own responsible process. `AXIsProcessTrusted` was false. Even so, `AXUIElementCreateApplication(getpid())` read and set its own window's `AXPosition`/`AXSize`. A process's AX calls on itself are answered inside the process, without TCC. This is the run in the table below: real `axWindows`, with `Trusted` forced true because the Arranger's caller checks it.
- **Must run on the main thread.** The first attempt made these calls from a background goroutine and died with SIGTRAP inside `AXUIElementSetAttributeValue`, because AppKit answers the in-process AX request on the calling thread. Gocast is not affected: `runAction` runs on the main thread, and its target is never Gocast itself (`frontmostOther` and the panel's target exclude Gocast's pid). Other apps' windows go over IPC from any thread.
- Run from the agent's shell it is trusted (TCC credits the responsible app) and the results are the same. An NSWindow `setFrame` seam (`WINACCEPT_SEAM=1`) also matches, except that `setFrame` ignores a minimum size: left-third measured 504 wide instead of 600. AX applies the app's own limits, as a real app's window would.

| Action | Expected (x, y, w, h) | Measured |
|---|---|---|
| Left Half | 0, 33, 756, 949 | 0, 33, 756, 949 |
| Right Half | 756, 33, 756, 949 | 756, 33, 756, 949 |
| Top Half | 0, 33, 1512, 475 | 0, 33, 1512, 475 |
| Bottom Half | 0, 508, 1512, 474 | 0, 508, 1512, 474 |
| Top Left | 0, 33, 756, 475 | 0, 33, 756, 475 |
| Top Right | 756, 33, 756, 475 | 756, 33, 756, 475 |
| Bottom Left | 0, 508, 756, 474 | 0, 508, 756, 474 |
| Bottom Right | 756, 508, 756, 474 | 756, 508, 756, 474 |
| Left Third | 0, 33, 504, 949 | 0, 33, 504, 949 |
| Center Third | 504, 33, 504, 949 | 504, 33, 504, 949 |
| Right Third | 1008, 33, 504, 949 | 1008, 33, 504, 949 |
| Left Two Thirds | 0, 33, 1008, 949 | 0, 33, 1008, 949 |
| Right Two Thirds | 504, 33, 1008, 949 | 504, 33, 1008, 949 |
| Maximize | 0, 33, 1512, 949 | 0, 33, 1512, 949 |
| Almost Maximize | 76, 80, 1360, 855 | 76, 80, 1360, 855 |
| Reasonable Size | 252, 152, 1008, 711 | 252, 152, 1008, 711 |
| Center (from 200, 183, 700, 500) | 406, 258, 700, 500 | 406, 258, 700, 500 |
| Make Larger (from the same) | 124, 136, 852, 594 | 124, 136, 852, 594 |
| Make Smaller (from the same) | 276, 230, 548, 406 | 276, 230, 548, 406 |
| Restore (after Left Half, then Bottom Right) | 200, 183, 700, 500 | 200, 183, 700, 500 |
| Restore again | `ErrNotMoved` (notice) | `ErrNotMoved` |
| Next / Previous Display, one screen | `ErrOneScreen` (notice) | `ErrOneScreen` |
| Left Third, window min 600×400 | 0, 33, 600, 949 | 0, 33, 600, 949 |
| Bottom Right, window min 600×400 | 756, 508, 756, 474 | 756, 508, 756, 474 |

Moving between two displays was not measured, because there was only one. It is covered by unit tests over fake screens in `sysact_test.go`. Other apps' windows over IPC, enhanced-UI apps and full-screen windows are still manual tests.
- **Never tried on the dev Mac:** lock, sleep, displays off, restart, shut down, log out, quit all, empty trash, eject, appearance. See Manual tests.

## Open issues

- **Platform:**
  - `minimumSystemVersion` is 13.0, MyGo's floor.
  - Releases are arm64 only (`mygo build` builds for this Mac; `-platform darwin/universal` would add Intel). A universal (Intel too) build is planned for a later release.
- **Signing.** Developer ID Application, hardened runtime, library validation on. The disk image is notarized and stapled after `mygo build` (RELEASING.md); `macos.notarize` is not used because it needs a notarytool keychain profile.
- **Unbundled app names.** An unbundled binary gets app names in English from Launch Services; `Localized(App.Locale())` corrects them.

## Terminal theming options

This is what `plugins/terminal` allows, at the MyGo version in go.mod, and what Gocast uses of it (termlook.go, theme.go). Sources: `plugins/terminal/{terminal.go,theme.go,ghostty.go,font.go,paint.go,view.go}` and `docs/plugins/terminal.md`.

**Summary:**

| Want | Possible? | How |
| --- | --- | --- |
| Glass showing through the terminal | Yes | `Options.Transparent` |
| A semi-transparent background (a tint) | Yes, indirectly | `Transparent` plus a translucent background on an element under the view. The theme's `Background` alpha is ignored. |
| Foreground, background, cursor, cursor text, selection colors | Yes | `Theme` fields |
| A custom 16-color palette | Yes | `Theme.Palette [16]style.Color`. Colors 16–255 are always xterm's cube and grays. |
| Ghostty themes | Yes | `GhosttyTheme(name)`, `GhosttyThemes()`, `ParseGhosttyTheme(data)` |
| Separate light and dark themes, switched live | Yes, automatically | `Options.Theme` + `Options.DarkTheme`, chosen by the window's appearance |
| Change colors in a running terminal | Yes | `SetTheme(light, dark)`, `SetMinimumContrast(r)` |
| Font family, size, weight, line height, cell width, features | Yes, live | `Font` + `SetFont` |
| Padding | Only at `New` | `Options.Padding{X, Y}`. There is no setter. |
| Cursor shape and blink | Only at `New` | `Options.Cursor` (block, bar, underline) and `NoBlink`. Programs may change the shape. |

**Transparency.** `Options.Transparent` leaves the terminal's background undrawn, so the window's material (or anything under the view) shows through. This works like Ghostty's background-opacity:
- Cells with a background color of their own still draw it.
- A background a program sets with OSC 11 is also drawn, over the whole view.

`theme.apply` passes only RGB to libghostty-vt, so a translucent `Theme.Background` is not possible. For a tint, paint it under the view:

```go
ui.Column().Style(style.Grow(1), style.Background(k.glassTint.Alpha(terminalTint))).Children(func() { // 0.88
	terminal.View(term).Style(style.Grow(1))
})
// with
terminal.New(terminal.Options{Transparent: true, Theme: light, DarkTheme: dark, …})
```

Still set `Theme.Background` to the color the terminal shows on: the tint over the average glass, e.g. `#F6F6F8` / `#1C1C1E`. It is used in three places:
- the text under a block cursor (when `CursorText` is zero);
- the reference for `MinimumContrast` (cells without a background are measured against `Theme.Background`, not against the real glass);
- the light/dark answer to programs (CSI ? 996 n, mode 2031) and OSC 11 queries.

**Colors.** `terminal.Theme`:

```go
type Theme struct {
	Foreground, Background style.Color
	Cursor, CursorText     style.Color // zero: foreground / background
	Selection, SelectionText style.Color // zero: the foreground, a third opaque / the cell's own colors
	Search, SearchText, SearchSelected, SearchSelectedText style.Color // zero: Ghostty's amber/orange
	Palette [16]style.Color // black, red, green, yellow, blue, magenta, cyan, white, then bright
}
```

`Selection` may be translucent: it is filled over the cells with its alpha. Programs can still change colors (OSC 4/10/11/12) until the terminal resets.

The defaults are `terminal.LightTheme()` and `terminal.DarkTheme()`: MyGo's window background and text with VS Code's palette. They apply when `Options.Theme` is nil. Gocast always gives its own: `terminalTheme` (theme.go) for its look, and for the Ghostty look, the default, the colors of the user's Ghostty configuration (`ghosttyTheme`, termlook.go).

**Light and dark.** Give both themes. The view picks `DarkTheme` when the window's theme is dark, so `GOCAST_APPEARANCE` and a system switch apply live with no code:

```go
opts.Theme, opts.DarkTheme = terminalThemes(prefs)
// later, as the accent color changes:
term.SetTheme(terminalThemes(prefs))
```

When the scheme flips, programs that asked (mode 2031) are told, as in Ghostty.

**Minimum contrast.** `Options.MinimumContrast` (a WCAG ratio, 1–21; 0 = off) and `term.SetMinimumContrast(4.5)`. Gocast's look uses 4.5 (`terminalContrast`), the Ghostty look 1. A cell's foreground is darkened or lightened toward black or white, keeping its hue, until it reaches the ratio against the cell's background (`Theme.Background` for cells without one). Faint text is then drawn at half alpha, so faint text stays below the ratio.

**Ghostty themes.**
- `terminal.GhosttyTheme("Catppuccin Latte")` returns a new `*Theme`. Several hundred themes are embedded in `ghostty_themes.go` (iTerm2-Color-Schemes, MIT).
- A file in `~/.config/ghostty/themes/<name>` comes first, and an absolute path names a theme file.
- `terminal.GhosttyThemes()` lists the names, for a picker.
- `terminal.ParseGhosttyTheme([]byte)` reads Ghostty's format (`palette = N=#rrggbb`, `background`, `foreground`, `cursor-color`, `cursor-text`, `selection-background`, `selection-foreground`). Missing colors come from Light/DarkTheme.

The result is a plain `*Theme`, so it can be adjusted afterwards (e.g. `th.Cursor = accent`).

**Font.** `terminal.Font{Family, Size, Weight, Features, CellWidth, LineHeight, Thicken, Antialiased}`:
- `Family` is a comma list as `ui.Element.Font` takes it ("monospace" by default; app fonts via `ui.RegisterFont`).
- `Size` defaults to 13.
- `LineHeight` is a multiplier (1.2 = Ghostty's adjust-cell-height 20%).
- Features are OpenType tags ("-calt").
- `term.SetFont(f)` applies live and resets zoom (Gocast already uses it for the font-size setting and ⌘+/−).

**Padding.** `Options.Padding{X, Y}` in DIPs (default 6×4; negative = none). It is fixed at `New`: there is no `SetPadding`. `PaddingColor` (`PaddingBackground` / `PaddingExtend` / `PaddingExtendAlways`) extends cell backgrounds into the padding. With `Transparent` and `PaddingBackground` the padding shows the glass. Gocast sets none (`-1, -1`) and pads the element around the view.

To change the room around the grid live (e.g. room for a floating capsule at the bottom), pad or margin the element around `terminal.View`. With `Transparent` it looks the same as terminal padding. The grid resizes either way, so programs get SIGWINCH.

**Cursor.** `Options.Cursor` (`CursorBlock`, `CursorBar`, `CursorUnderline`) and `Options.NoBlink` are fixed at `New`; programs can change the shape (DECSCUSR). Its color is `Theme.Cursor`, which can be the accent: `th.Cursor = accent`, `th.CursorText = th.Background`.

**Not possible:**
- per-cell or whole-terminal opacity other than `Transparent` (no background-opacity number);
- blur or vibrancy of the terminal's own (that comes from the window's `Vibrancy`);
- a palette beyond the 16 colors;
- changing padding or cursor style after `New`.
