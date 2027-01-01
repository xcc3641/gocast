<h1 align="center">
  <a href="https://gocast.yichenlab.com"><img src="icon/icon.png" alt="Gocast app icon" width="128" height="128"></a><br>
  Gocast
</h1>

<p align="center">
  One key. Apps and terminal, right there.
</p>

<p align="center">
  <a href="https://gocast.yichenlab.com"><strong>Website</strong></a> ·
  <a href="#install"><strong>Install</strong></a> ·
  <a href="https://gocast.yichenlab.com/changelog/"><strong>Changelog</strong></a> ·
  <a href="https://gocast.yichenlab.com/support/"><strong>Support</strong></a>
</p>

<p align="center">
  <a href="https://github.com/xcc3641/gocast/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/xcc3641/gocast?style=flat-square&label=release"></a>
  <a href="https://github.com/xcc3641/gocast/actions/workflows/ci.yml"><img alt="Build status" src="https://img.shields.io/github/actions/workflow/status/xcc3641/gocast/ci.yml?branch=main&style=flat-square&label=build"></a>
  <img alt="macOS 13 or later, Apple silicon" src="https://img.shields.io/badge/macOS-13%2B%20%C2%B7%20Apple%20silicon-black?style=flat-square&logo=apple">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white">
  <a href="LICENSE"><img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-blue?style=flat-square"></a>
</p>

<p align="center">
  English · <a href="README.zh-Hans.md">简体中文</a>
</p>

<p align="center">
  <img src="docs/images/search-panel-en.png" alt="The Gocast search panel, listing the apps and presets used most" width="720">
</p>

Gocast is a small, native launcher for the Mac. Press ⌘Space to open any app, ⌃\` for a terminal that drops down from the top of the screen, and ⌃⌘V for everything you copied. Lock the screen, change the volume, snap a window to the left half or jot down a note from the same search field. Give any app, preset or action its own shortcut, and type math, units or currencies to get the answer right there.

No account, no data collected, free and open source.

[See everything it does →](https://gocast.yichenlab.com)

## Install

**One line.** Paste this into Terminal. It downloads the latest release, checks it is the official build, puts it in Applications (or `~/Applications`), and opens Gocast. No admin password, and macOS won't ask whether to open it. You can read the [install script](install.sh) first.

```sh
curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh
```

To uninstall:

```sh
curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh -s -- --uninstall
```

Your presets, settings and clipboard history stay.

**Homebrew.** If you use Homebrew:

```sh
brew install xcc3641/tap/gocast
```

Gocast still updates itself after that. To uninstall, run `brew uninstall gocast`; it quits Gocast and stops the floating terminal first. Add `--zap` to delete your presets, settings and history too. Anything in iCloud Drive is not deleted.

**Disk image.** Prefer to drag it yourself: download the latest `.dmg` from [Releases](https://github.com/xcc3641/gocast/releases/latest), open it, and drag Gocast to Applications. It is notarized by Apple, so it opens with a double-click.

Requires macOS 13 or later on Apple silicon. Spotlight uses ⌘Space by default, so Gocast starts on ⌥⇧Space until you turn Spotlight's shortcut off; [here's how](https://gocast.yichenlab.com/support/).

## Command line

Write and find notes, and control Keep Awake, without leaving the terminal:

```sh
gocast note "Buy milk"
git diff | gocast note
gocast note search invoice --json
gocast awake 2h
```

First, find gocast Terminal Command in Settings › General. If there’s an Install button, click it. If it says Installed, you’re ready to go. `gocast help` lists every command. It can’t delete or overwrite notes, and it can’t read your clipboard history.

## Your data

Gocast only goes online to check for updates (and download them when there is one) and to fetch exchange rates once a day, and both can be turned off. Your presets, settings, notes, clipboard history, and a record of what you open from search and the words you typed to find it (so your usual picks come first; the words are kept for 17 days) are all in `~/Library/Application Support/com.hugo.gocast/`, and none of it is uploaded by default. If you turn on iCloud sync (beta), what you choose also goes in your own iCloud Drive: notes, or your shortcuts, settings and terminal presets. Clipboard history, the record of what you open, and the values of environment variables are never synced. [Privacy policy →](https://gocast.yichenlab.com/privacy/)

## Contributing

Bug reports and ideas are welcome in [Issues](https://github.com/xcc3641/gocast/issues). To build from source or send a change, start with [CONTRIBUTING.md](CONTRIBUTING.md).

## Thanks

Built with [MyGo](https://github.com/egoist/mygo). The terminal runs on libghostty-vt from [Ghostty](https://ghostty.org), pinyin search uses [go-pinyin](https://github.com/mozillazg/go-pinyin), and exchange rates come from [Frankfurter](https://frankfurter.dev). Inspired by Raycast and Ghostty's quick terminal; not affiliated with either.

## License

[Apache License 2.0](LICENSE). Bundled software is listed in [NOTICE](NOTICE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
