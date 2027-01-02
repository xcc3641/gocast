"""The groups of the release check, each a letter: RELEASING.md says what they are for. Usage: groups.py H O U ..."""
import concurrent.futures, glob, json, os, re, shutil, subprocess, sys, time, traceback
from check import *

CMD_W = 'keystroke "w" using command down'


def O():
    """Each window opened once and used, from the first time Gocast is opened to its removal."""
    install("to")
    fetch("to", "install.sh")
    dmg = glob.glob("to/*.dmg")[0]
    r = run("spctl", "-a", "-vv", "-t", "open", "--context", "context:primary-signature", dmg)
    check("the disk image is notarized", "Notarized Developer ID" in r.stderr, r.stderr)
    check("and stapled", run("xcrun", "stapler", "validate", dmg).returncode == 0)
    check("the app is accepted", "accepted" in run("spctl", "-a", "-vv", APP).stderr)
    run("open", APP)
    until("the first time, a window shows", windows)
    time.sleep(2)
    shot("first")
    quit_()

    settings()
    start()
    works()
    textedit()
    for text in ("first copied words", "second copied words"):
        subprocess.run(["pbcopy"], input=text, text=True)
        time.sleep(1.5)  # it looks at the clipboard now and then
    key("key code 9 using {control down, option down}")
    shows("first copied words")
    shows("second copied words")
    shot("clipboard")
    key('keystroke "first"')
    until("the clipboard's history finds one", lambda: "second copied" not in ui("tree"))
    close()

    i = note("A note")
    open_note(i)
    key('keystroke " typed here"')
    until("the note takes what is typed", lambda: count("typed here") == 1, detail=notes)
    shot("note")
    close(CMD_W)
    quit_()

    script_version = re.search(r"^version='(.*)'", open("to/install.sh").read(), re.M)[1]
    check("install.sh installs this version", script_version == version("to"), script_version)
    link = "/usr/local/bin/gocast"
    run("sudo", "ln", "-sf", CLI, link)
    run("sudo", "chown", os.environ["USER"], "/usr/local/bin")
    start()
    r = run("sh", "to/install.sh", "--uninstall", stdin=subprocess.DEVNULL)
    check("install.sh --uninstall removes it", r.returncode == 0 and not os.path.exists(APP), r)
    check("and the command", not os.path.lexists(link))
    check("no terminals are left", wait(lambda: not hosts()))
    check("the notes stay", count("typed here") == 1)


def U():
    """The settings window, every page of it, and the sync of settings between two data folders."""
    install("to")

    def mac(name, command, font, **env):  # a Mac's data folder
        d = "/tmp/mac-" + name
        shutil.rmtree(DATA, ignore_errors=True)
        settings(syncSettings=True, fontSize=font, appHotkeys={"com.apple.Calculator": "Ctrl+Alt+K"} if name == "a" else {})
        preset = {"id": name, "name": name, "dir": os.path.expanduser("~"), "command": command, "env": env}
        json.dump({"presets": [preset]}, open(DATA + "/presets.json", "w"))
        swap(DATA, d)

    def swap(a, b):
        shutil.rmtree(b, ignore_errors=True)
        shutil.move(a, b)

    def read(name):
        return json.load(open(DATA + "/" + name))

    def cloud():
        files = [os.path.join(d, f) for d, _, fs in os.walk(CLOUD) for f in fs]
        return "\n".join(open(f, errors="replace").read() for f in files)

    def both():
        return {p["name"] for p in read("presets.json")["presets"]} == {"a", "b"}

    os.makedirs("/tmp/cloud")
    mac("a", "echo one", 15, TOKEN="SECRET-A")
    mac("b", "echo two", 12, KEY="SECRET-B")

    swap("/tmp/mac-a", DATA)
    start(GOCAST_ICLOUD=CLOUD)
    until("the first Mac's settings are in the folder", lambda: "echo one" in cloud(), 40, cloud)
    check("it kept a copy of those before", len(glob.glob(DATA + "/settings-backup-*")) == 1)
    quit_()
    swap(DATA, "/tmp/mac-a")

    swap("/tmp/mac-b", DATA)
    start(GOCAST_ICLOUD=CLOUD)
    until("the second has both presets", both, 40, lambda: read("presets.json"))
    until("and the folder's settings", lambda: read("settings.json").get("fontSize") == 15, 40)
    check("and its app's shortcut", read("settings.json").get("appHotkeys") == {"com.apple.Calculator": "Ctrl+Alt+K"})
    until("its preset is in the folder", lambda: "echo two" in cloud(), 40, cloud)
    here = json.dumps(read("presets.json"))
    check("no preset's values are synced", "SECRET" not in cloud() and "SECRET-A" not in here and "SECRET-B" in here)
    check("no preset ran by itself", not hosts())
    quit_()
    swap(DATA, "/tmp/mac-b")

    swap("/tmp/mac-a", DATA)
    for locale, look in (("zh-Hans", "light"), ("zh-Hans", "dark"), ("en", "light")):
        start(locale, GOCAST_ICLOUD=CLOUD, GOCAST_APPEARANCE=look)
        until("the first has both presets too", both, 40, lambda: read("presets.json"))
        check("and its own value still", "SECRET-A" in json.dumps(read("presets.json")))
        open_settings()
        for page in ("pageShortcuts", "pagePresets", "pageClipboard", "pageSync", "pageGeneral"):
            press(label(page))
            time.sleep(.8)
            shot("%s-%s-%s" % (page, locale, look))
            ui("scroll", "700", "400", "-60")
            time.sleep(.5)
            shot("%s-%s-%s-end" % (page, locale, look))
        press("Gocast")
        shows(label("aboutCheck"))
        shot("about-%s-%s" % (locale, look))
        close(CMD_W)
        quit_()
    check("no sync stopped, in Gocast's log", not stops(), stops())


def updated(old, want, secs):
    """The Gocast running, old, gives way to another of the version want."""
    at = time.time()
    until("%s opens in its place" % want, lambda: pids() and pids() != old and version() == want, secs,
          lambda: (version(), pids(), staged()))
    say("   %.0f s after it was ready" % (time.time() - at))
    until("the command answers", lambda: cmd("note", "list").returncode == 0)
    check("it says its version", cmd("--version").stdout.split() == ["gocast", want], cmd("--version").stdout)


def update(old, new, **more):
    """The package old in use, until new is ready to take its place."""
    install(old)
    kept = {"fontSize": 15, "calculatorOff": True, "syncNotes": False, **more}
    settings(updatesCheckedAt=None, **kept)
    start(GOCAST_UPDATE_IDLE="5s")
    check("it starts from " + version(old), version() == version(old))
    note("One note\n\nwith a line")
    note("Another")
    before = notes()
    until("%s is downloaded" % version(new), staged, 90)

    def intact():
        now = json.load(open(DATA + "/settings.json"))
        check("the settings are kept", all(now.get(k, False) == v for k, v in {**BASE, **kept}.items()), now)
        check("the notes are kept", notes() == before and len(before) == 2, notes())
        check("no window came", not windows(), windows())
        cmd("note", "append", list(before)[0], "a line more")
        check("the command writes", count("a line more") == 1)
    return pids(), intact


def H():
    """The version before updates itself to this one: by itself, and by the button that says so."""
    image("from")
    feed("to")
    # The first group: no key was pressed on this Mac yet, so the time it is left alone counts from its start.
    old, intact = update("from", "to")
    updated(old, version("to"), 200)
    intact()
    works()
    crashes()
    old, intact = update("from", "to", autoRelaunch=False)
    panel()
    shows("is ready")
    shot("ready")
    press("*Relaunch")
    updated(old, version("to"), 30)
    intact()


def K():
    """Updated from each of the versions KEPT names, every setting, preset and note is kept, the syncs on."""
    feed("to")
    run("launchctl", "setenv", "GOCAST_ICLOUD", CLOUD)  # for the one that opens itself, too
    own = {"updatesCheckedAt", "updatedTo", "keepAwake"}  # what Gocast itself writes as it runs
    for tag in os.environ.get("KEPT", "").split():
        say("-- from", tag)
        which = "kept-" + tag
        os.environ[which.upper()] = tag
        install(which)
        shutil.rmtree("/tmp/cloud", ignore_errors=True)
        os.makedirs("/tmp/cloud")
        data = "internal/setsync/testdata/"
        old = data + tag + ".json"  # what 0.5.1 wrote; the later ones have every setting
        had = json.load(open(old if tag == "v0.5.1" else data + "full.json"))
        had.update(autoUpdate=True, autoRelaunch=True, syncNotes=True)
        had["presetHotkeys"] = {"p1": "Ctrl+Alt+1", "p2": "Ctrl+Alt+2"}  # of presets.json: one of no preset is dropped
        for k in ("syncStopClosed", *own):  # the sync goes on here, and an update is due
            had.pop(k, None)
        os.makedirs(DATA, 0o700)
        json.dump(had, open(DATA + "/settings.json", "w"))
        shutil.copy(data + "presets.json", DATA + "/presets.json")
        start(GOCAST_ICLOUD=CLOUD)
        check("it starts from " + tag, "v" + version() == tag)
        for k in range(12):
            note("Note %d\n\nwith *a line* and 一行字" % k)
        until("the folder has the notes", lambda: len(notes(CLOUD)) == 12 and notes(CLOUD) == notes(), 60, lambda: len(notes(CLOUD)))
        until("%s is downloaded" % version("to"), staged, 90)

        def kept():
            now = json.load(open(DATA + "/settings.json"))
            return {k: v for k, v in now.items() if k not in own}, json.load(open(DATA + "/presets.json")), notes()
        before = kept()
        lost = {k: (v, before[0].get(k)) for k, v in had.items() if before[0].get(k) != v}
        check("%s itself has all %d settings" % (tag, len(had)), not lost, lost)
        updated(pids(), version("to"), 240)
        time.sleep(15)  # the syncs have passed
        after = kept()
        for what, a, b in zip(("setting", "preset", "note"), before, after):
            check("every %s is kept, %d of them" % (what, len(a if what != "preset" else a["presets"])), a == b, (a, b))
        check("and in the folder", notes(CLOUD) == after[2], len(notes(CLOUD)))
        # It writes the files itself, and nothing goes.
        note("One more")
        sync_page("kept-" + tag, "syncSynced")
        quit_()
        last = kept()
        check("nor as it writes them", last[:2] == before[:2] and len(last[2]) == 13 and all(last[2].get(i) == t for i, t in before[2].items()), last)
    run("launchctl", "unsetenv", "GOCAST_ICLOUD")
    check("no sync stopped, in Gocast's log", not stops(), stops())


def Z():
    """This one updates itself to a build with a higher number, back, and is put in its place again."""
    image("to")
    feed("back")
    old, intact = update("to", "back")
    updated(old, version("back"), 200)
    intact()
    works()
    quit_()
    shutil.rmtree(APP)
    run("ditto", image("to"), APP)
    start()
    check("this one again", version() == version("to"))
    check("the notes are still there", count("a line more") == 1 and len(notes()) == 2, notes())
    works()


def N():
    """The notes' sync, a folder in place of iCloud Drive: one note changed on two Macs at once."""
    install("to")
    for locale, look in (("zh-Hans", "light"), ("en", "dark")):
        quit_()
        for d in (DATA, "/tmp/cloud"):
            shutil.rmtree(d, ignore_errors=True)
        os.makedirs("/tmp/cloud")
        env = {"GOCAST_ICLOUD": CLOUD, "GOCAST_APPEARANCE": look}
        settings()
        start(locale, **env)
        i = note("Weekly meeting\n" + "\n".join("Line %d, with some words in it." % k for k in range(1, 31)))
        for k in range(24):
            note("Test note %d\nA sentence." % k)
        quit_()
        settings(syncNotes=True)
        start(locale, **env)
        until("25 notes are in the folder", lambda: len(notes(CLOUD)) == 25, 60, lambda: len(notes(CLOUD)))
        check("a copy of those before is kept", len(glob.glob(DATA + "/notes-backup-*")) == 1)
        until("both sides are alike", lambda: notes(CLOUD) == notes())
        quit_()

        for folder, text in ((NOTES, "added here"), (CLOUD, "added elsewhere")):
            open("%s/%s.md" % (folder, i), "a").write("\n" + text)
            time.sleep(1.1)
        start(locale, **env)
        until("both texts are kept", lambda: len(notes()) == 26 and count("added here") == count("added elsewhere") == 1, 40, notes)
        open_note(i)
        shows(label("syncOpenOther"))
        shot("other-%s-%s" % (locale, look))
        key('keystroke "typed sentence. "')
        press(label("syncOpenOther"))
        time.sleep(1)
        press(label("syncOpenOther"))
        time.sleep(1)
        key('keystroke "and more. "')
        until("what is typed is there once", lambda: count("typed sentence. ") == count("and more. ") == 1, detail=lambda: notes()[i])
        check("in the note opened", "typed sentence. " in notes()[i] and "and more. " in notes()[i])
        script('tell application "System Events" to tell process "Gocast" to set size of window 1 to {360, 240}')
        time.sleep(1)
        shot("small-%s-%s" % (locale, look))
        key('keystroke "p" using command down')
        time.sleep(1)
        shot("list-%s-%s" % (locale, look))
        key("key code 53")
        close(CMD_W)
        until("the folder has what is here", lambda: notes(CLOUD) == notes() and len(notes()) == 26, 40, lambda: len(notes(CLOUD)))
        sync_page("sync-%s-%s" % (locale, look), "syncSynced")
        quit_()
    check("no sync stopped, in Gocast's log", not stops(), stops())

    # The folder can't be read any more, as it happened with iCloud Drive.
    run("launchctl", "setenv", "GOCAST_ICLOUD", CLOUD)  # for the one it opens itself
    settings(syncNotes=True)
    start(**env)
    os.chmod(CLOUD, 0)
    note("Not in the folder yet")
    sync_page("lost", "syncLost")
    was = pids()
    press(label("syncReopen"))
    until("it opens again by its button", lambda: pids() and pids() != was, 40, pids)
    shows(label("syncStillLost"), 40)  # the page opens by itself
    shot("still-lost")
    os.chmod(CLOUD, 0o755)
    until("the folder is read again, by itself", lambda: notes(CLOUD) == notes(), 90, lambda: len(notes(CLOUD)))
    shows(whole("syncSynced"))
    quit_()

    # Refused from the start: Allow Access… opens Gocast again. The system
    # has no question for a plain folder, which leaves System Settings.
    os.chmod(CLOUD, 0)
    start(**env)
    sync_page("refused", "syncAllow")
    was = pids()
    press(label("syncAllow"))
    until("Allow Access… opens it again", lambda: pids() and pids() != was, 40, pids)
    shows(label("syncNoPermission"), 40)
    shot("asked-no-one")
    check("the system forgot its answer", "asking again" not in gocast_log(), gocast_log())
    os.chmod(CLOUD, 0o755)
    shows(whole("syncSynced"), 90)
    quit_()
    run("launchctl", "unsetenv", "GOCAST_ICLOUD")

    shutil.rmtree(DATA)
    settings(syncNotes=True)
    start()
    i = note("No iCloud here")
    check("without iCloud, notes work", count("No iCloud here") == 1)
    sync_page("no-icloud", "syncNoDrive")
    check("and Gocast's log says why it stopped", stops(), gocast_log())


def stops():
    """The lines of Gocast's log that say a sync stopped."""
    return [l for l in gocast_log().splitlines() if "sync: stopped:" in l]


def whole(key):
    """A text as ui.swift prints it where it is all there is: not as a part of
    another, as "Synced" is of the text under the switches."""
    return '"%s"' % label(key)


def sync_page(name, says):
    """Settings' page of the sync, and what it says there."""
    open_settings()
    press(label("pageSync"))
    shows(whole(says), 40)
    shot(name)


def A():
    """The gocast command while Gocast is closed: it opens without a window, once, whoever asks."""
    install("to")
    settings()
    for turn in range(4):
        quit_()
        textedit()
        with concurrent.futures.ThreadPoolExecutor(10) as ex:
            done = list(ex.map(lambda k: cmd("note", "turn %d, %d;" % (turn, k)), range(10)))
        check("10 commands at once work", all(r.returncode == 0 for r in done), [r.stderr for r in done])
        check("10 notes", all(count("turn %d, %d;" % (turn, k)) == 1 for k in range(10)))
        time.sleep(2)
        check("one Gocast, no window", len(pids()) == 1 and not windows(), (pids(), windows()))
        check("the app in front stays so", ui("front") == "TextEdit", ui("front"))


def F():
    """The command installed by Settings, with an administrator's password, and removed."""
    install("to")
    settings()
    start()
    admin, password, link = "checkadmin", "check-Pw-4291", "/usr/local/bin/gocast"
    run("sudo", "sysadminctl", "-addUser", admin, "-password", password, "-admin")
    run("sudo", "mkdir", "-p", "/usr/local/bin")
    run("sudo", "chown", "root:wheel", "/usr/local/bin")

    def answer(name):
        dialog = 'tell application "System Events" to tell (first process whose name is "SecurityAgent") to '
        until("macOS asks for the password", lambda: script(dialog + "count windows") == "1")
        time.sleep(1)
        shot("dialog-" + name)
        script(dialog + 'set value of text field 1 of window 1 to "%s"' % admin)
        script(dialog + 'set value of text field 2 of window 1 to "%s"' % password)
        key("key code 36")

    def zsh(line):
        return run("env", "-i", "HOME=" + os.environ["HOME"], "TERM=xterm", "/bin/zsh", "-lic", line, stdin=subprocess.DEVNULL)

    open_settings()
    press(label("pageGeneral"))
    ui("scroll", "700", "400", "-60")
    press(label("cliInstall"))
    answer("install")
    until("the command is installed", lambda: os.path.lexists(link))
    r = zsh("gocast note from-zsh")
    check("it works in a new zsh", count("from-zsh") == 1, r)
    shows(label("cliRemove"))
    shot("installed")
    press(label("cliRemove"))
    answer("remove")
    until("the command is removed", lambda: not os.path.lexists(link))
    shows(label("cliInstall"))


def S():
    """The notes window's scroll bar, the system set to always show them."""
    run("defaults", "write", "-g", "AppleShowScrollBars", "Always")
    install("to")
    settings()
    for look in ("light", "dark"):
        start(GOCAST_APPEARANCE=look)
        open_note(note("A long note\n" + "\n".join("Line %d, with some words in it." % k for k in range(1, 101))))
        shot("scrollbar-" + look)
        ui("scroll", "600", "400", "60")
        time.sleep(.5)
        shot("scrollbar-%s-middle" % look)
        close(CMD_W)
        quit_()
    run("defaults", "delete", "-g", "AppleShowScrollBars")


def I():
    """iCloud Drive in a folder Gocast may not read: Settings says so."""
    install("to")
    settings(syncNotes=True)
    os.makedirs(CLOUD)
    os.chmod(CLOUD, 0)
    start(GOCAST_ICLOUD=CLOUD)
    sync_page("no-permission", "syncNoPermission")


def P():
    """After publishing: Homebrew, the install script and the version before all get the one checked."""
    def signature():
        return re.search(r"^CDHash=(\w+)", run("codesign", "-dvvv", APP).stderr, re.M)[1]
    unfeed()
    install("to")
    want = signature()
    shutil.rmtree(APP)
    r = run("brew", "install", "--cask", "xcc3641/tap/gocast", stdin=subprocess.DEVNULL)
    check("Homebrew installs it", os.path.exists(APP) and signature() == want, (version(), r.stdout, r.stderr))
    run("brew", "uninstall", "--cask", "xcc3641/tap/gocast")
    url = "https://github.com/%s/releases/latest/download/install.sh" % REPO
    r = run("sh", "-c", "curl -fsSL %s | sh" % url)
    check("the install script installs it", os.path.exists(APP) and signature() == want, (version(), r.stdout, r.stderr))
    old, intact = update("from", "to")
    updated(old, version("to"), 200)
    intact()
    check("the version before gets the same", signature() == want)


def one(group):
    """Runs a group on a Mac without Gocast's data, and tells how it went."""
    at = time.time()
    fails.clear()
    GROUP[0] = group
    say("=== %s: %s" % (group, globals()[group].__doc__))
    try:
        reset()
        globals()[group]()
        crashes()
    except Exception:
        check("it ran to its end", False, traceback.format_exc())
    if fails:
        shot("failed")
    if gocast_log():
        print("Gocast's log:\n" + gocast_log())
    return "%s %s, %.0f s%s" % (group, "FAILED" if fails else "ok", time.time() - at, "".join("\n    " + f for f in fails))


if __name__ == "__main__":
    if os.environ.get("WAIT") == "true":
        await_package()
    results = []
    for letter in sys.argv[1:]:
        results.append(one(letter))
        say("=== " + results[-1])
    summary = "\n".join(results)
    print("\nRESULTS\n" + summary)
    open(os.environ["GITHUB_STEP_SUMMARY"], "a").write("```\n%s\n```\n" % summary)
    sys.exit("FAILED" in summary)
