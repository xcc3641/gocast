# Releasing

For maintainers. Releases are published as GitHub releases of
[xcc3641/gocast](https://github.com/xcc3641/gocast), which installed apps
check for updates: `updates` in [mygo.config.ts](mygo.config.ts) holds the public key
and that repository (see the Updates section of
[docs/dev-notes.md](docs/dev-notes.md)). Releases are built on a
maintainer's Mac, not in CI.

You need:

- The `mygo` CLI at the version go.mod pins (`mygo version`;
  [CONTRIBUTING.md](CONTRIBUTING.md) installs it).
- The GitHub CLI (`gh`), signed in with access to the repository.
- A Developer ID Application certificate in a keychain codesign searches,
  and its name in `MACOS_SIGNING_IDENTITY`, which `macos.signingIdentity`
  in mygo.config.ts reads (set it in your shell's profile, as
  `export MACOS_SIGNING_IDENTITY="Developer ID Application: …"`). Without
  it the build is signed ad hoc and notarization refuses it.
- The update signing key (`MYGO_UPDATER_PRIVATE_KEY`), from the
  maintainers' secret store. `mygo keygen` made it with its public half,
  which is `updates.publicKey` in mygo.config.ts.
- Credentials for `xcrun notarytool` (an App Store Connect API key or an
  Apple ID with an app-specific password).

Never commit the update key, the certificate, or any password, paste them
anywhere, or keep them in the repository.

## Cut a release

1. Bump `version` in [mygo.config.ts](mygo.config.ts).
2. In [CHANGELOG.md](CHANGELOG.md), turn `## [Unreleased]` into
   `## [x.y.z] - YYYY-MM-DD` for that version. The section is required:
   `mygo build` stops without it, and it is the release notes the update
   window shows, so write it for users, in Chinese and English.
3. Make sure the checks in [CONTRIBUTING.md](CONTRIBUTING.md) pass and
   THIRD_PARTY_NOTICES.md is current. Commit, tag `vx.y.z` and push both.
4. Once CI is green on the pushed branch, start the check on GitHub's Macs,
   then the build at once: the check gets its Mac meanwhile, and waits there for
   the package (see "Checks on GitHub's Macs"):

   ```sh
   gh workflow run release-check.yml -f to=vx.y.z -f wait=true
   ```

   Build and upload with the update signing key:

   ```sh
   MYGO_UPDATER_PRIVATE_KEY="$(cat path/to/mygo-update.key)" \
     mygo build -upload
   ```

   The build signs with the Developer ID in `macos.signingIdentity` under
   the hardened runtime. It builds the app, the disk image, the update
   archive and manifest (`gocast-x.y.z-darwin-arm64.tar.gz`,
   `update-darwin-arm64.json`), the deltas from earlier versions,
   `install.sh` and `SHA256SUMS`, and uploads them to a **draft** release
   for the version on xcc3641/gocast. Without the key, `mygo build` still
   builds the app and the disk image but skips the update files ("Not
   signing an update"), which is fine for local builds, and `-upload`
   refuses to run.
5. Copy the install script the build wrote over the one in the repository,
   then put back what Gocast adds to it: `stop_terminal_host` and
   `remove_command`, and their calls in `macos_uninstall`, which end the
   terminals still running and remove the `gocast` command's link as
   `install.sh --uninstall` removes the app (`mygo build` has no hook for
   it; `git diff install.sh` shows them gone). Commit it if it changed: the
   README points people at it. Copy it back over the build's, for step 7
   to upload.

   ```sh
   cp build/darwin-arm64/install.sh install.sh
   git diff install.sh   # put stop_terminal_host and remove_command back
   cp install.sh build/darwin-arm64/install.sh
   ```

6. Notarize the disk image and staple the ticket to it:

   ```sh
   xcrun notarytool submit build/darwin-arm64/gocast-x.y.z-arm64.dmg --wait <credentials>
   xcrun stapler staple build/darwin-arm64/gocast-x.y.z-arm64.dmg
   spctl -a -vv -t open --context context:primary-signature build/darwin-arm64/gocast-x.y.z-arm64.dmg
   ```

   `spctl` should say "source=Notarized Developer ID". `macos.notarize` in
   mygo.config.ts is not used, as it needs a notarytool keychain profile.
7. Stapling changes the disk image, and step 5 the install script, so
   regenerate their lines of `SHA256SUMS` and put them back on the draft:

   ```sh
   cd build/darwin-arm64
   grep -v ' gocast-x.y.z-arm64.dmg$' ../SHA256SUMS | grep -v ' install.sh$' > ../SHA256SUMS.new
   shasum -a 256 gocast-x.y.z-arm64.dmg install.sh >> ../SHA256SUMS.new
   mv ../SHA256SUMS.new ../SHA256SUMS
   shasum -a 256 -c ../SHA256SUMS   # every line should say OK
   cd ../..
   gh release upload vx.y.z build/darwin-arm64/gocast-x.y.z-arm64.dmg build/darwin-arm64/install.sh build/SHA256SUMS --clobber
   ```

8. Wait for the check to pass, look at its pictures and at the draft on GitHub
   (its notes and assets), then publish it:

   ```sh
   gh release edit vx.y.z --draft=false --latest
   ```

   Publishing makes it the latest release: installed apps find it on their
   next automatic check, or when the user chooses Check for Updates.

   The push of `main` updates the website, whose changelog should show the
   version within a few minutes: <https://gocast.yichenlab.com/changelog/>.
   It doesn't if the last commit pushed says `[skip ci]`: Cloudflare then
   skips the website, and GitHub the tests. A squashed pull request can carry
   those words over from one of its commits: take them out of its message.
   If it happened, see [website/README.md](website/README.md).

   Publish a beta (`x.y.z-beta.n`) with `--prerelease` in place of
   `--latest`, and stop here: installed apps, the install script and the
   Homebrew cask stay on the latest release.

   An update from 0.3.x can't put the old version back if the new one
   fails to start (0.3's updater keeps none), so try that update on a real
   0.3.x before publishing the first 0.4. From 0.4 on it is put back (see
   "MyGo 1.0 basics" in docs/dev-notes.md).
9. Try the install script once it is published (it quits the Gocast that runs on
   this Mac, even with another folder to install in: open it again after):

   ```sh
   curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh
   ```

   GitHub's `releases/latest` can lag about 30 seconds after publishing,
   so a check right away may still get the previous release.
10. Update the Homebrew cask in
    [xcc3641/homebrew-tap](https://github.com/xcc3641/homebrew-tap)
    (`brew install xcc3641/tap/gocast`): set `version` and `sha256` in
    `Casks/gocast.rb` to the stapled disk image's, then check and push:

    ```sh
    sha=$(grep ' gocast-x.y.z-arm64.dmg$' build/SHA256SUMS | cut -d' ' -f1)
    cd path/to/homebrew-tap
    sed -i '' -e 's/^  version ".*"/  version "x.y.z"/' -e "s/^  sha256 \".*\"/  sha256 \"$sha\"/" Casks/gocast.rb
    brew style Casks/gocast.rb
    brew audit --cask --online xcc3641/tap/gocast   # with the tap tapped
    git commit -am "gocast x.y.z" && git push
    ```

    From 0.4.2 on the cask also links the command, in a line after `app`
    (add it once): `binary "#{appdir}/Gocast.app/Contents/Resources/bin/gocast"`.
    It reaches new installs only: who has Gocast already clicks Install in
    Settings.

    The cask says `auto_updates true`: installed apps still update
    themselves, and `brew upgrade` leaves them alone.

Installed apps update only from builds that had `updates` in mygo.config.ts:
builds made before it never update themselves.

## Checks on GitHub's Macs

The finished package is run on GitHub's fresh Macs before it is published
([release-check.yml](.github/workflows/release-check.yml), `.github/check`), so
nothing is tried on a Mac in use. From the draft to "checked" takes 10 minutes
at most: the five groups of every release run 5 minutes together, the rest is
waiting for a Mac.

CI must be green on the pushed branch before the package is built: a test that
fails later costs a new build, a new notarization and new checks.

```sh
gh workflow run release-check.yml -f to=v0.6.2 -f wait=true      # before the build: waits for the draft
gh workflow run release-check.yml -f to=v0.6.2                   # the draft is there, updated from the latest release
gh workflow run release-check.yml -f to=v0.6.2 -f groups=U       # one group again
gh workflow run release-check.yml -f to=v0.6.2 -f systems="macos-26 macos-15"
gh workflow run release-check.yml -f to=v0.6.2 -f from=v0.6.0    # updated from another version
gh workflow run release-check.yml -f to=v0.6.2 -f back=next-test # and Z, back being a draft with a higher number
gh run list -w release-check.yml -L 1                            # its number, for the next two
gh run watch <number>                                            # its page has the results, group by group
gh run download <number> -D /tmp/shots                           # look at the pictures
```

With `wait` the order is: start the check, then the build at once. Once it has a
Mac, the check looks every 10 seconds, for 15 minutes at most, until every file
`SHA256SUMS` names is in the draft, uploaded after the check was started, and the
disk image is notarized: an older draft of the same version is never tested, nor
what the build uploads before step 6. If it gives up, start it again.

One Mac for each system runs the groups one after the other, and goes on after
one that failed. They take a minute or two each, while a free Mac can take ten
minutes to come, and GitHub runs at most five at a time for an account: a Mac
for each group (`-f split=true`) mostly waits, and its jobs block each other.
For the same reason don't start more than is needed, and cancel a run once a
newer one replaces it (`gh run cancel <number>`; the same inputs again do so by
themselves).

| Group | What it checks | Minutes |
| --- | --- | --- |
| H | The update from the version before, by itself and by its Relaunch button; settings and notes kept | 1.3 |
| K | With `kept`, tags: the update from each of them; every setting, preset and note kept, the syncs on. For a release that changes how any of these is kept | 2 each |
| O | Notarization; each window opened once and used; `install.sh --uninstall` | 0.6 |
| U | Every page of Settings, in both languages and looks; the sync of settings between two data folders | 1.2 |
| N | The sync of notes, and a note changed on two Macs at once | 1.3 |
| S | The notes' scroll bar, the system set to always show them | 0.2 |
| Z | With a `back`: the update to it, and this version in its place again | 1.2 |
| A | The `gocast` command while Gocast is closed | 0.3 |
| F | The command installed and removed in Settings, with a password | 0.3 |
| I | What Settings says when iCloud Drive may not be read | 0.2 |
| P | After publishing: Homebrew, the install script and the update from github.com | 2.1 |

H, O, U, N and S run for every release, H first, as an update by itself waits for
a Mac left alone. The others run when what they check changed.
How many systems depends on that too:

- Only looks, texts and small fixes: macOS 26.
- The framework, updating or syncing changed: macOS 15 and 26, and Z.

A group that fails is run again alone, not all of them. A check that is broken
itself is mended once; if that is not enough, check the same by a simpler way.

An update by itself waits until the Mac was left alone for 2 minutes. The check
starts Gocast with `GOCAST_UPDATE_IDLE=5s`, which versions up to 0.6.0 don't
know: from those it takes up to 2 minutes more.

Typing Chinese with Squirrel (Rime) in the terminal needs a person at a
keyboard: GitHub's Macs can't select Squirrel, in TextEdit either. Try it by hand
when the terminal's input or MyGo changed.

## Signing

Releases are signed with a Developer ID certificate and notarized by
Apple, so they open with a double-click. Builds from source
(`mygo build -sign -`) work the same, but macOS asks for permissions again
after each build. Updates and the install script check the Ed25519
signature against the public key in mygo.config.ts.
