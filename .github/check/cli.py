"""The gocast command of 0.6.0, on a fresh Mac. sys.argv[1]: the points to check, as letters."""
import base64, collections, concurrent.futures as cf, getpass, glob, json, os, random, re, shutil, signal, subprocess, sys, threading, time, traceback
sys.path.insert(0, os.path.dirname(__file__))
import check as K
from check import say, check, run, procs, hosts, ver, wait, shot, stop, install, settings, crashes, key, staged, fails, APP, DATA, BASE, mac
CLI = APP + "/Contents/Resources/bin/gocast"; NOTES = DATA + "/Notes"; ME = getpass.getuser()
DMG = glob.glob("next/*.dmg")[0]; ADMIN = "cliadmin"; PW = "check-Pw-4291"; MAYBE = "may not have finished"
class Result: pass
fed = []
def feed():
    if not fed: fed.append(1); K.feed()
def cmd(*a, exe=CLI, timeout=60, **k):
    r, t = Result(), time.time(); r.start = t
    try: p = subprocess.run([exe, *a], capture_output=True, text=True, timeout=timeout, **k); r.rc, r.out, r.err = p.returncode, p.stdout.strip(), p.stderr.strip()
    except OSError as e: r.rc, r.out, r.err = 127, "", "exec: %s" % e.strerror
    except subprocess.TimeoutExpired: r.rc, r.out, r.err = -9, "", "TIMED OUT"
    r.end = time.time(); r.secs = r.end - t; return r
def tell(r): return "rc %d in %.2f s: %s %s" % (r.rc, r.secs, r.out[:200], r.err[:300])
def notes():
    d = {}
    for p in glob.glob(NOTES + "/*.md"):
        try: d[os.path.basename(p)[:-3]] = open(p, encoding="utf-8").read()
        except FileNotFoundError: pass
    return d
def count(tok): return sum(t.count(tok) for t in notes().values())
def ident(r): m = re.search(r"ID (\S+)$", r.out); return m and m[1]
def ui(*a): return run("./ui", *a).stdout.strip()
def quit_(): # as its Quit does, not a signal
    ui("quit"); ok = wait(lambda: not procs(), 20)
    if ok is None: say("   it would not quit"); stop()
def wipe(): quit_() if procs() else None; stop(); shutil.rmtree(DATA, ignore_errors=True)
class Watch: # Gocast's windows and the app in front, all along
    def __enter__(s): s.f = open("/tmp/watch", "w"); s.p = subprocess.Popen(["./ui", "watch"], stdout=s.f); time.sleep(1); return s
    def __exit__(s, *a):
        s.p.kill(); s.p.wait(); s.f.close(); l = [x.rstrip("\n").split(" ", 2) for x in open("/tmp/watch")]; l = [x for x in l if len(x) == 3]
        s.n = len(l); s.front = list(dict.fromkeys(x[1] for x in l)); s.wins = list(dict.fromkeys(x[2] for x in l if x[2]))
def textedit():
    open("/tmp/a.txt", "w").write("the user writes here\n"); run("open", "-a", "TextEdit", "/tmp/a.txt"); wait(lambda: ui("front") == "TextEdit", 20); time.sleep(2)
def settled(label, res):
    """Each command that said it did it did so once; one that failed, not at all, unless it said it may have."""
    allnotes = "\n\0".join(notes().values()); bad, maybe, tally = [], [], collections.Counter()
    for tok, r in res:
        n = allnotes.count(tok); m = MAYBE in r.err
        tally[(r.rc, re.sub(r"“.*?”|[0-9]{4}-[0-9-]+", "…", (r.err or r.out)[:90]))] += 1
        if m: maybe.append((tok, n))
        if n != 1 if r.rc == 0 else n > (1 if m else 0): bad.append((tok, n, tell(r)))
    for k, v in tally.most_common(): say("   %4d × rc %d %s" % (v, *k))
    if maybe: say("   may not have finished:", maybe)
    return check(label + ": each of %d commands there as often as it said" % len(res), not bad, bad[:12] or "")

def A():
    install(DMG); textedit()
    with Watch() as w: r = cmd("note", "x from A"); time.sleep(6)
    say("  ", tell(r)); check("A clean, closed: the command works", r.rc == 0); check("A note file there", count("x from A") == 1, notes()); check("A no window", not w.wins, w.wins); check("A TextEdit stays in front", w.front == ["TextEdit"], (w.front, w.n)); check("A it runs", len(procs()) == 1, procs()); shot("A-after")
    say("A how long, closed: %.2f s" % r.secs); say("A how long, open: %.2f s" % cmd("note", "x2").secs)
    for i in range(3): quit_(); r = cmd("note", "again %d" % i); say("A closed again:", tell(r))
    quit_(); r = cmd("note", "secret", env=dict(os.environ, FOO_SECRET="1", GOCAST_ACTIONS_DRY="1")); time.sleep(2); p = procs()[0][0]; e = run("sudo", "ps", "eww", "-p", str(p)).stdout
    check("A with a secret: works", r.rc == 0 and count("secret") == 1, tell(r)); check("A the secret isn't in Gocast's environment", "FOO_SECRET" not in e and "PATH=" in e, e.splitlines()[-1][-700:])
    quit_(); subprocess.Popen(["open", "-g", APP, "--args", "--relaunched"], env=dict(os.environ, FOO_SECRET="1")); wait(procs, 20); time.sleep(2); e = run("sudo", "ps", "eww", "-p", str(procs()[0][0])).stdout; say("   control, by a plain open: ps shows it:", "FOO_SECRET" in e); quit_(); crashes("A")
def B():
    for round_ in ("no data folder", "data there", "data there 2", "data there 3"):
        if round_ == "no data folder": wipe()
        else: quit_()
        textedit(); seen, on = set(), [True]
        def look():
            while on[0]: seen.update(p for p, _ in procs()); time.sleep(.05)
        t = threading.Thread(target=look); t.start()
        with Watch() as w:
            with cf.ThreadPoolExecutor(10) as ex: res = [(tok, f.result()) for tok, f in [(tok, ex.submit(cmd, "note", tok)) for tok in ["b%s-%d;" % (round_[-1], i) for i in range(10)]]]
            time.sleep(3)
        on[0] = False; t.join(); say("B %s: %.2f to %.2f s" % (round_, min(r.secs for _, r in res), max(r.secs for _, r in res))); settled("B " + round_, res)
        check("B %s: all 10 worked" % round_, all(r.rc == 0 for _, r in res), [tell(r) for _, r in res if r.rc]); check("B %s: 10 notes" % round_, len({ident(r) for _, r in res}) == 10); check("B %s: one process" % round_, len(seen) == 1, seen); check("B %s: no window, TextEdit in front" % round_, not w.wins and w.front == ["TextEdit"], (w.wins, w.front))
    wipe(); settings(BASE)
    for at in (-.3, -.1, 0, .1, .3, .7, 1.5):
        quit_() if procs() else None; textedit(); tok = "user%s;" % at; o = []
        def user(): o.append(run("open", "-a", "Gocast"))
        with Watch() as w:
            a, b = (threading.Timer(max(0, -at), lambda: o.append(cmd("note", tok))), threading.Timer(max(0, at), user)); a.start(); b.start(); a.join(); b.join(); time.sleep(4)
        r = [x for x in o if isinstance(x, Result)][0]; u = [x for x in o if not isinstance(x, Result)][0]
        check("B the user opens it %+.1f s: note saved" % at, r.rc == 0 and count(tok) == 1, tell(r)); check("   one process", len(procs()) == 1, procs()); check("   the panel shows for the user", bool(w.wins), (u.returncode, u.stderr, w.wins, w.front))
    crashes("B")
def keys(s): return subprocess.Popen(["osascript", "-e", 'tell application "System Events"\n%s\nend tell' % s], stderr=subprocess.PIPE, text=True)
def C():
    wipe(); settings(BASE); n = ident(cmd("note", "C note")); time.sleep(8); r = cmd("note", "open", n); say("   open:", tell(r)); time.sleep(4); foc = [ui("focus", "Gocast")]; [(time.sleep(1), foc.append(ui("focus", "Gocast"))) for _ in range(8) if "AXTextArea" not in foc[-1]]; check("C the note's text has the keyboard", "AXTextArea" in foc[-1], foc); shot("C-0-open")
    keys('key code 125 using command down\nkeystroke " typed-first"').wait(); time.sleep(.6); shot("C-1-before")
    k = keys('keystroke " typed-unsaved"'); k.wait(); f = notes()[n]; r = cmd("note", "append", n, "the appended line"); f2 = notes()[n]; time.sleep(.3); shot("C-2-after")
    say("   the file as the command began:", repr(f), "; right after:", repr(f2)); check("C the text wasn't saved yet as the line came", "typed-unsaved" not in f); check("C appended", r.rc == 0, tell(r)); check("C typed text kept, line there", f2.startswith("C note typed-first typed-u") and f2.endswith("\nthe appended line"), repr(f2)); say("   the window:", ui("tree", "Gocast")[:3000])
    words = ["w%03d" % i for i in range(1, 121)]; typed = " " + " ".join(words); k = keys("\n".join('keystroke " %s"\ndelay 0.03' % w for w in words)); time.sleep(1); res = []; t = time.time()
    for i in range(12): res.append(("seq%02d;" % i, cmd("note", "append", n, "seq%02d;" % i)))
    with cf.ThreadPoolExecutor(6) as ex: res += [(tok, f.result()) for tok, f in [(tok, ex.submit(cmd, "note", "append", n, tok)) for tok in ["par%02d;" % i for i in range(18)]]]
    say("C 30 appends took %.1f s; still typing: %s" % (time.time() - t, k.poll() is None)); k.wait(); time.sleep(1.5); shot("C-3-end"); f = notes()[n]; print(f)
    check("C all 30 worked", all(r.rc == 0 for _, r in res), [tell(r) for _, r in res if r.rc]); settled("C 30 appends", res); check("C typed text whole", typed in f.replace("\n", "\n"), ""); l = f.split("\n"); check("C every line is one of its own", all(l.count(tok) == 1 for tok, _ in res)); check("C no other copy of the note", len(notes()) == 1, list(notes())); crashes("C")
def X():
    """Whether what is typed after gocast note open goes into the note."""
    def types(label, n):
        at = time.time(); up = wait(K.visible, 20); say("   the window was there after %.1f s more" % (time.time() - at)) if up else say("   NO WINDOW"); time.sleep(1); f = ui("focus", "Gocast"); tok = "typed-%d;" % len(done); done.append(tok); key('keystroke "%s"' % tok); time.sleep(1.5); g = notes().get(n, ""); shot("X-%d" % len(done)); check("X %s: typing goes into the note" % label, tok in g, (f, "after: " + ui("focus", "Gocast"), g)); return tok in g
    done = []
    for front in ("TextEdit", "Terminal"):
        for how in ("right after a command opened Gocast", "note open itself opens Gocast", "Gocast up for 8 s", "opened by the user, 8 s"):
            wipe(); settings(BASE); n = ident(cmd("note", "X note")); textedit()
            if front == "Terminal": run("open", "-a", "Terminal"); time.sleep(4)
            quit_()
            if "user" in how: run("open", APP); time.sleep(8); key("key code 53"); key("key code 53")
            elif "itself" not in how: cmd("note", "list")
            if "up for" in how: time.sleep(8)
            say(front, how, tell(cmd("note", "open", n))); label = "%s in front, %s" % (front, how)
            if not types(label, n):
                say("   clicked into:", ui("press", "Gocast", "Note, X note")); types(label + ", after a click", n)
            key('keystroke "w" using command down'); say("   closed:", not K.visible()); cmd("note", "open", n); types(label + ", closed and opened again", n); key('keystroke "w" using command down')
    wipe(); settings(BASE); n = ident(cmd("note", "X note")); textedit(); run("open", APP); time.sleep(2); key('keystroke "notes"'); shot("X-panel"); key("key code 36"); types("control: from the search panel", n)
def D():
    wipe(); settings(BASE); a, b = ident(cmd("note", "D closed")), ident(cmd("note", "D opened")); res, on, quits = [], [True], []
    def work(i):
        k = 0
        while on[0]:
            k += 1; tok = "%s%d-%04d;" % (mark[0], i, k); r = cmd(*[("note", "append", a, tok), ("note", "append", b, tok), ("note", "new", tok), ("note", "append", b, tok)][i]); res.append((tok, r)); time.sleep(random.random() * .1)
    mark = ["d"]
    for label, end in (("quit", lambda: ui("quit")), ("SIGTERM", lambda: [os.kill(p, signal.SIGTERM) for p, _ in procs()])):
        on[0] = True; res.clear(); before = len(notes()); mark[0] = "d" if label == "quit" else "s"; ts = [threading.Thread(target=work, args=(i,)) for i in range(4)]; [t.start() for t in ts]; k = 0
        for k in range(12 if label == "quit" else 5):
            time.sleep(1); 
            if k % 2: cmd("note", "open", b)
            time.sleep(random.random() * 1.5); was = procs(); end(); w = wait(lambda: not set(procs()) & set(was), 15); quits.append(w is not None)
        time.sleep(2); on[0] = False; [t.join() for t in ts]; time.sleep(1); check("D %s, %d times: it went each time" % (label, len(quits)), all(quits), quits); quits = []
        settled("D " + label, res); say("   longest: %.1f s" % max(r.secs for _, r in res)); check("D %s: no copies of a note" % label, len(notes()) - before <= sum(1 for t, r in res if t[1] == "2"), (before, len(notes()))); f = notes(); check("D %s: each line of its own" % label, all(re.fullmatch(r"([ds]\d-\d{4};)?|D closed|D opened", x) for i in (a, b) for x in f[i].split("\n")), [x for i in (a, b) for x in f[i].split("\n") if not re.fullmatch(r"([ds]\d-\d{4};)?|D closed|D opened", x)][:5])
    crashes("D")
def E():
    say("   the shell of", ME, run("dscl", ".", "-read", "/Users/" + ME, "UserShell").stdout.strip(), os.environ.get("SHELL")); check("E nothing installed", not os.path.lexists("/usr/local/bin/gocast") and not os.path.lexists("/opt/homebrew/bin/gocast"))
    for sh in ("/bin/bash", "/bin/zsh"):
        wipe(); settings(dict(BASE)); run("open", "-g", "--env", "SHELL=" + sh, APP, "--args", "--relaunched"); wait(procs, 20); time.sleep(4); textedit()
        key("key code 17 using {control down, option down}"); time.sleep(6); say("   terminal:", hosts()); n = os.path.basename(sh)
        key('keystroke "gocast note from-the-terminal-%s"' % n); key("key code 36"); time.sleep(2); key('keystroke "echo $0 $PATH > /tmp/where; type gocast >> /tmp/where"'); key("key code 36"); key('keystroke "Gocast note caps-in-%s; echo $?"' % n); key("key code 36"); time.sleep(2); shot("E-" + n)
        say("  ", open("/tmp/where").read().strip() if os.path.exists("/tmp/where") else "nothing typed"); run("rm", "-f", "/tmp/where")
        check("E %s in the floating terminal: works, nothing installed" % n, count("from-the-terminal-" + n) == 1, notes()); check("E Gocast in capitals there (%s)" % n, count("caps-in-" + n) == 1, notes()); key("key code 17 using {control down, option down}")
    for how in ("open", "closed"):
        if how == "closed": quit_()
        textedit()
        with Watch() as w: r = run("/bin/bash", "-c", 'PATH="$PATH:%s"; Gocast note caps-%s' % (os.path.dirname(CLI), how)); time.sleep(3)
        check("E Gocast note caps from bash, Gocast %s: works" % how, r.returncode == 0 and count("caps-" + how) == 1, (r.stdout, r.stderr)); check("   no window", not w.wins and w.front == ["TextEdit"], (w.wins, w.front))
    crashes("E")
def fresh(c="command -v gocast; gocast --version", sh="/bin/zsh"):
    r = run("env", "-i", "HOME=" + os.environ["HOME"], "USER=" + ME, "LOGNAME=" + ME, "TERM=xterm", "SHELL=" + sh, sh, "-lic", c, stdin=subprocess.DEVNULL, cwd="/tmp"); return (r.stdout.strip() + " | " + r.stderr.strip()[-300:]).strip(" |")
def general(name):
    if not ui("press", "Gocast", "General")[:1].isdigit() or not K.visible():
        for how in ("comma", "row", "row, Return"):
            if not procs(): textedit(); run("open", APP); wait(procs, 20); time.sleep(4)
            if not K.visible(): K.panel(); time.sleep(1)
            if how == "comma": key('keystroke "," using command down')
            else: say("   Settings' row:", ui("press", "Gocast", "Settings…")); how == "row" or key("key code 36")
            time.sleep(3)
            if ui("press", "Gocast", "General")[:1].isdigit(): say("   Settings opened by", how); break
    time.sleep(2); w = ui("at", "Gocast", "gocast Terminal Command"); ui("scroll", "600", "400", "-60"); time.sleep(1.5); t = ui("tree", "Gocast"); shot(name)
    for _ in range(10): # a slow Mac: its controls are not told yet
        if "AXButton" in t: break
        say("   no controls yet:", t[:80]); time.sleep(3); ui("at", "Gocast", "gocast Terminal Command"); ui("scroll", "600", "400", "-60"); time.sleep(1.5); t = ui("tree", "Gocast"); shot(name + "-again")
    if "Terminal Command" not in t: say(w, t[:6000])
    return t
def row(t): # of the command, in Settings
    for s in ("Installed with Homebrew", "Installed. Open", "another gocast command", "Couldn", "Write and find notes"):
        if s in t: return s
    return "?"
AGENT = 'tell application "System Events" to tell (first process whose name is "SecurityAgent")\n%s\nend tell'
def agent(): return [l.split(None, 1)[1] for l in run("ps", "-axo", "pid=,comm=").stdout.splitlines() if "SecurityAgent" in l and "Helper" not in l]
def answer(name, cancel=False):
    """The system's dialog for an administrator: a picture of it, then the password, or Cancel."""
    a = wait(agent, 15); time.sleep(3); shot(name); say("   dialog:", a, "osascript:", [l for l in run("ps", "-axo", "args=").stdout.splitlines() if "administrator privileges" in l][:1])
    if not a: return False
    r = run("osascript", "-e", AGENT % "get {role, name, description, value} of every UI element of window 1", timeout=30); say("   in it:", r.stdout.strip()[:1500], r.stderr.strip()[:300])
    if cancel:
        r = run("osascript", "-e", AGENT % 'click (first button of window 1 whose name is "Cancel")', timeout=30); say("   Cancel:", r.stdout.strip(), r.stderr.strip()[:300])
        if r.returncode: key("key code 53")
        return wait(lambda: not dialog(), 10) is not None
    r = run("osascript", "-e", AGENT % ('set value of text field 1 of window 1 to "%s"\ndelay 0.3\nset value of text field 2 of window 1 to "%s"' % (ADMIN, PW)), timeout=30); say("   filled in:", r.returncode, r.stderr.strip()[:300]); time.sleep(.5)
    if r.returncode: key('keystroke "%s"' % PW)
    shot(name + "-filled"); r = run("osascript", "-e", AGENT % 'click (first button of window 1 whose name is "OK")', timeout=30); say("   OK:", r.stdout.strip(), r.stderr.strip()[:300])
    if r.returncode: key("key code 36")
    return wait(lambda: not dialog(), 15) is not None
def dialog(): return any("administrator privileges" in l for l in run("ps", "-axo", "args=").stdout.splitlines())
LINK = "/usr/local/bin/gocast"
def rootdir(): run("sudo", "mkdir", "-p", "/usr/local/bin"); run("sudo", "chown", "root:wheel", "/usr/local/bin"); run("sudo", "chmod", "755", "/usr/local/bin"); say("  ", run("ls", "-ld", "/usr/local/bin").stdout.strip())
def infront(how): time.sleep(3); shot("F-front-" + how); check("F %s: Settings in front again" % how, ui("top") == "Gocast" and "Settings" in ui("focus", "Gocast"), (ui("top"), ui("focus", "Gocast")))
def F():
    r = run("sudo", "sysadminctl", "-addUser", ADMIN, "-password", PW, "-admin"); say("an administrator:", r.returncode, r.stderr.strip()[-200:]); say("the password is right:", run("dscl", ".", "-authonly", ADMIN, PW).returncode)
    wipe(); settings(BASE); rootdir(); t = general("F-0-settings"); check("F Settings offers Install", row(t) == "Write and find notes", row(t))
    say("   Install:", ui("press", "Gocast", "Install")); ok = answer("F-1-dialog-cancel", True); infront("canceled"); t = general("F-2-canceled"); check("F canceled: nothing installed, nothing said", ok and not os.path.lexists(LINK) and row(t) == "Write and find notes", (ok, row(t)))
    say("   Install:", ui("press", "Gocast", "Install")); ok = answer("F-3-dialog"); check("F the dialog took the password", ok); infront("installed"); t = general("F-4-installed"); check("F installed", row(t) == "Installed. Open", row(t)); say("  ", run("ls", "-l", LINK).stdout.strip(), run("ls", "-l", LINK).stderr.strip())
    w = fresh(); check("F in a fresh login zsh", w.split("\n")[0] == LINK and "0.6.0" in w, w); r = fresh("gocast note from-fresh-zsh"); check("F and it works", count("from-fresh-zsh") == 1, r); say("   bash:", fresh(sh="/bin/bash"))
    if not ok: return
    say("   Remove:", ui("press", "Gocast", "Remove")); ok = answer("F-5-dialog-remove"); infront("removed"); t = general("F-6-removed"); check("F removed", ok and not os.path.lexists(LINK) and row(t) == "Write and find notes", (os.path.lexists(LINK), row(t))); w = fresh("command -v gocast"); check("F gone from a fresh zsh", LINK not in w, w)
    say("   Install again:", ui("press", "Gocast", "Install")); answer("F-7-again"); time.sleep(3); say("   there:", os.path.lexists(LINK)); crashes("F")
def J():
    for how in ("root's folder", "the user's folder"):
        if not os.path.exists(APP): install(DMG)
        if how == "the user's folder":
            run("sudo", "rm", "-f", LINK); run("sudo", "chown", ME, "/usr/local/bin"); wipe(); settings(BASE); t = general("J-user-before"); say("   Install:", ui("press", "Gocast", "Install")); time.sleep(3); check("J folder of the user's own: installed, no dialog", os.path.lexists(LINK) and not dialog(), os.path.lexists(LINK)); general("J-user-installed")
        elif not os.path.lexists(LINK): rootdir(); run("sudo", "ln", "-s", CLI, LINK); say("   link made by hand")
        cmd("note", "kept-%s;" % how); r = run("sh", "next/install.sh", "--uninstall", stdin=subprocess.DEVNULL); say("  ", r.returncode, r.stdout.strip(), r.stderr.strip())
        check("J %s: the app is gone, not running" % how, r.returncode == 0 and not os.path.exists(APP) and not procs() and not hosts(), (procs(), hosts())); check("J %s: the notes stay" % how, count("kept-%s;" % how) == 1)
        if how == "root's folder": say("J root's: the command is left:", os.path.lexists(LINK), run("ls", "-ld", "/usr/local/bin").stdout.strip()); check("J root's: it says how to remove it", "sudo rm " + LINK in r.stdout or not os.path.lexists(LINK)); say("   by its words:", run("sudo", "rm", LINK).returncode)
        check("J %s: the command is gone" % how, not os.path.lexists(LINK)); w = fresh("command -v gocast"); check("   from a fresh zsh too", w == "", w)
    crashes("J")
def rootowned(): return run("sudo", "find", DATA, "-not", "-user", ME).stdout.split("\n")[:-1]
def allprocs(): return [l for l in run("ps", "-axo", "user=,pid=,args=").stdout.splitlines() if "Gocast.app/Contents" in l]
def I():
    if not os.path.exists(APP): install(DMG)
    wipe(); settings(BASE); home = os.environ["HOME"]; os.makedirs(home + "/.ssh", 0o700, exist_ok=True); run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", "/tmp/sshkey"); open(home + "/.ssh/authorized_keys", "a").write(open("/tmp/sshkey.pub").read()); os.chmod(home + "/.ssh/authorized_keys", 0o600)
    say("Remote Login:", run("sudo", "launchctl", "load", "-w", "/System/Library/LaunchDaemons/ssh.plist").stderr.strip()); run("sudo", "dseditgroup", "-o", "edit", "-a", ME, "-t", "user", "com.apple.access_ssh"); time.sleep(3)
    ssh = lambda c: run("ssh", "-i", "/tmp/sshkey", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR", "localhost", c, stdin=subprocess.DEVNULL, timeout=90)
    if ssh("true").returncode:
        print(run("ls", "-lde", home, home + "/.ssh", home + "/.ssh/authorized_keys").stdout, subprocess.run("sudo /usr/sbin/sshd -T | grep -i 'allow\\|deny\\|authorized\\|strict\\|pubkeyauth'; ls /etc/ssh/sshd_config.d; dscl . -read /Groups/com.apple.access_ssh GroupMembership; sudo log show --last 1m --style compact --predicate 'process BEGINSWITH \"sshd\"' | tail -15", shell=True, capture_output=True, text=True).stdout)
        subprocess.run("printf 'StrictModes no\\nPubkeyAuthentication yes\\nAuthorizedKeysFile .ssh/authorized_keys\\n' | sudo tee /etc/ssh/sshd_config.d/000-check.conf; sudo launchctl kickstart -k system/com.openssh.sshd", shell=True, capture_output=True); time.sleep(3)
    r = ssh("echo $SSH_CONNECTION; launchctl managername"); check("I ssh works", r.returncode == 0, (r.stdout.strip(), r.stderr.strip())); say("   asuser here:", run("launchctl", "managername").stdout.strip())
    for how in ("closed", "open"):
        textedit(); check("   Gocast is " + how, bool(procs()) == (how == "open"), procs())
        with Watch() as w: t = time.time(); r = ssh("'%s' note ssh-%s" % (CLI, how)); t = time.time() - t; time.sleep(3)
        check("I from ssh, Gocast %s: works" % how, r.returncode == 0 and count("ssh-" + how) == 1, "%.1f s %s %s" % (t, r.stdout.strip(), r.stderr.strip())); check("   no window", not w.wins and w.front == ["TextEdit"], (w.wins, w.front)); say("  ", allprocs())
    r = run("sudo", "sysadminctl", "-addUser", "cliother", "-password", "other-Pw-1"); say("another user:", run("id", "cliother").stdout.strip()[:120]); cmd("note", "private-text"); before = notes()
    other = lambda *a, h=None: cmd("-u", "cliother", "-H", "env", *(["HOME=" + h] if h else []), *a, exe="sudo", cwd="/tmp")
    for how in ("open", "closed"):
        if how == "closed": quit_()
        for a in (("note", "from-other"), ("note", "list"), ("note", "search", "private"), ("awake", "status")):
            for h in (None, home): r = other(CLI, *a, h=h); check("I another user, Gocast %s, HOME %s, %s: refused" % (how, "of the owner" if h else "his own", " ".join(a)), r.rc not in (0, 127) and "private" not in r.out, tell(r))
        say("   Gocasts:", allprocs()); check("   none of his", not [l for l in allprocs() if l.startswith("cliother")]); 
        for a in (("ls", DATA), ("ls", NOTES), ("cat", NOTES + "/" + list(before)[0] + ".md"), ("sh", "-c", 'echo {} | nc -U "%s/command.sock"' % DATA)): r = other(*a); check("   he can't: " + a[0], r.rc != 0 and not r.out, tell(r))
    say("   mode:", run("ls", "-lde", DATA, NOTES).stdout.strip()); check("I the notes are as they were", notes() == before, len(notes()))
    for how in ("closed", "open"):
        if how == "open": cmd("note", "opens it"); 
        for a in ((CLI, "note", "from-root"), ("-H", CLI, "note", "from-root"), (CLI, "note", "list")):
            r = cmd(*a, exe="sudo"); check("I sudo %s, Gocast %s: refused" % (" ".join(a).replace(APP + "/Contents/Resources/bin/", ""), how), r.rc != 0 and count("from-root") == 0 and "private" not in r.out, tell(r))
        check("   none of root's runs, none started", not [l for l in allprocs() if l.startswith("root")] and bool(procs()) == (how == "open"), allprocs()); check("   nothing of root's in the data folder", not rootowned(), rootowned()); check("   nor a folder of root's own", run("sudo", "ls", "/var/root/Library/Application Support/com.hugo.gocast").returncode != 0)
    r = cmd("note", "after-root"); check("I the user's own works after it", r.rc == 0, tell(r)); crashes("I")
def brew(*a, **k): r = run("brew", *a, timeout=900, stdin=subprocess.DEVNULL, env=dict(os.environ, HOMEBREW_NO_AUTO_UPDATE="1", HOMEBREW_NO_ENV_HINTS="1", HOMEBREW_NO_INSTALL_CLEANUP="1", **k)); say("   brew", " ".join(a), "→", r.returncode); print((r.stdout + r.stderr).strip()[-3000:], flush=True); return r
def G():
    import hashlib
    for d in ("next", "back"): v = re.search(r"^version='(.*)'", open(d + "/install.sh").read(), re.M)[1]; check("G %s/install.sh installs that version" % d, any("-%s-" % v in f and "to" not in f for f in os.listdir(d)), v)
    stop(); shutil.rmtree(APP, ignore_errors=True); shutil.rmtree(DATA, ignore_errors=True); run("sudo", "rm", "-f", LINK); print(run("brew", "--version").stdout); say("Gatekeeper:", run("spctl", "--status").stdout.strip())
    subprocess.Popen([sys.executable, "-m", "http.server", "8099", "--bind", "127.0.0.1", "-d", "next"], stderr=subprocess.DEVNULL); time.sleep(1)
    brew("tap", "xcc3641/tap"); repo = run("brew", "--repository", "xcc3641/tap").stdout.strip(); src = open(repo + "/Casks/gocast.rb").read(); sha = hashlib.sha256(open(DMG, "rb").read()).hexdigest()
    s = re.sub(r'version ".*?"', 'version "0.6.0"', src); s = re.sub(r'sha256 ".*?"', 'sha256 "%s"' % sha, s); real = s
    s = re.sub(r'url "https.*?"', 'url "http://127.0.0.1:8099/gocast-#{version}-arm64.dmg"', s); assert s.count("binary") == 1 and s != real
    brew("tap-new", "--no-git", "check/local"); lr = run("brew", "--repository", "check/local").stdout.strip(); os.makedirs(lr + "/Casks", exist_ok=True); cask = lr + "/Casks/gocast.rb"
    if "trust" in run("brew", "commands", "--quiet").stdout.split(): brew("trust", "check/local")
    open(cask, "w").write(real); print(real[:900]); r = brew("style", "check/local/gocast"); check("G brew style", r.returncode == 0); r = brew("audit", "--cask", "check/local/gocast"); check("G brew audit --cask (the real URL, offline)", r.returncode == 0)
    open(cask, "w").write(s); r = brew("install", "--cask", "check/local/gocast"); check("G brew install", r.returncode == 0 and os.path.exists(APP))
    say("  ", run("ls", "-l", "/opt/homebrew/bin/gocast").stdout.strip(), "| quarantine:", run("xattr", "-p", "com.apple.quarantine", APP).stdout.strip()); w = fresh(); check("G the command in a fresh zsh", w.split("\n")[0] == "/opt/homebrew/bin/gocast" and "0.6.0" in w, w); textedit()
    with Watch() as wt: t = time.time(); r = fresh("gocast note brewed-first"); t = time.time() - t; shot("G-1-first-note"); time.sleep(3)
    check("G its first note, Gocast never opened: macOS asks first, the command says to open it", count("brewed-first") == 1 or "Couldn’t open Gocast" in r, "%.1f s: %s" % (t, r)); say("   windows:", wt.wins, wt.front, allprocs(), [l for l in run("ps", "-axo", "comm=").stdout.splitlines() if "CoreServicesUIAgent" in l])
    if count("brewed-first") != 1: # Gatekeeper asks: the user says Open
        print(run("osascript", "-e", 'tell application "System Events" to tell process "CoreServicesUIAgent" to get {role, name, value} of every UI element of window 1').stdout); say(run("osascript", "-e", 'tell application "System Events" to tell process "CoreServicesUIAgent" to click button "Open" of window 1').stderr); time.sleep(5); shot("G-2-after-open"); say("   ", allprocs()); r = fresh("gocast note brewed-second"); check("G a note once it was opened", count("brewed-second") == 1, r)
    t = general("G-3-settings"); check("G Settings: installed with Homebrew", row(t) == "Installed with Homebrew", row(t)); shot("G-3-settings"); r = brew("uninstall", "--cask", "check/local/gocast"); check("G brew uninstall removes both", r.returncode == 0 and not os.path.exists(APP) and not os.path.lexists("/opt/homebrew/bin/gocast"), (os.path.exists(APP), os.path.lexists("/opt/homebrew/bin/gocast"))); w = fresh("command -v gocast"); check("   gone from a fresh zsh", w == "", w); say("   left running:", allprocs()); check("   the notes stay", count("brewed-first") + count("brewed-second") > 0); stop()
    brew("untap", "-f", "check/local"); shutil.rmtree(DATA, ignore_errors=True)
    r = brew("install", "--cask", "xcc3641/tap/gocast"); check("G 0.5.1 by the real tap", r.returncode == 0 and ver() == "0.5.1"); run("xattr", "-dr", "com.apple.quarantine", APP); settings(BASE); K.SERVE = "next"; feed(); updates("G", "0.5.1", "0.6.0")
    r = cmd("note", "after-brew-update"); check("G the bundle's command works", r.rc == 0 and count("after-brew-update") == 1, tell(r)); say("   brew says:", run("brew", "list", "--cask", "--versions").stdout.strip(), os.path.lexists("/opt/homebrew/bin/gocast")); t = general("G-4-settings-updated"); check("G Settings: still installed with Homebrew", row(t) == "Installed with Homebrew", row(t)); w = fresh(); check("   and the command is the new one", "0.6.0" in w, w); crashes("G")
def updates(label, old, new):
    """The running old, updating itself to new."""
    run("open", APP, "--args", "--relaunched"); p = wait(procs, 20); check("%s %s runs" % (label, old), bool(p) and ver() == old, ver()); say("   staged:", wait(staged, 120)); t = time.time()
    n = wait(lambda: [q for q in procs() if q[0] != p[0][0]] if ver_() == new else None, 300); check("%s %s → %s by itself" % (label, old, new), bool(n), (procs(), ver_())); say("   %.0f s after it was ready" % (time.time() - t)); time.sleep(6)
def ver_():
    try: return ver()
    except Exception: return None
def H():
    install(glob.glob("new/*.dmg")[0]); settings(BASE); K.SERVE = "next"; feed(); updates("H", "0.5.1", "0.6.0"); r = cmd("note", "after 0.6.0"); check("H the command works right after", r.rc == 0, tell(r)); check("H it says 0.6.0", cmd("--version").out == "gocast 0.6.0", cmd("--version").out)
    a, b = ident(cmd("note", "H closed")), ident(cmd("note", "H opened")); cmd("note", "open", b); time.sleep(3); shot("H-opened"); key('keystroke "w" using command down'); check("   the window closed", not K.visible(), K.windows()); quit_()
    d = json.load(open(DATA + "/settings.json")); d.pop("updatesCheckedAt", None); json.dump(d, open(DATA + "/settings.json", "w")); K.SERVE = "next2"; run("open", APP, "--args", "--relaunched"); old = wait(procs, 20); cmd("note", "open", b); time.sleep(2); key('keystroke "w" using command down'); say("   staged:", wait(staged, 120), procs(), ver()); res, ts, seen, on = [], [], [], [True]
    def one(tok, k): r = cmd("note", "append", (a, b)[k % 2], tok); r.v = ver_(); res.append((tok, r))
    def look():
        while on[0]:
            s = (ver_(), tuple(p for p, _ in procs()));
            if not seen or seen[-1][1] != s: seen.append((time.time(), s)); say("   now", s)
            time.sleep(.05)
    lt = threading.Thread(target=look); lt.start(); k, until, t0 = 0, None, time.time()
    while time.time() - t0 < 330 and (until is None or time.time() < until):
        t = threading.Thread(target=one, args=("h%04d;" % k, k)); t.start(); ts.append(t); k += 1; time.sleep(.3)
        if until is None and ver_() == "0.6.1" and procs() and procs()[0][0] != old[0][0]: until = time.time() + 20
    [t.join() for t in ts]; on[0] = False; lt.join(); time.sleep(1); check("H 0.6.0 → 0.6.1 by itself while commands run", until is not None and ver_() == "0.6.1", (ver_(), procs())); settled("H", res)
    ok = sorted(r.end for _, r in res if r.rc == 0); gaps = sorted(((y - x, x - t0) for x, y in zip(ok, ok[1:])), reverse=True)[:3]; say("H the gap between two that worked: %s" % ", ".join("%.1f s (at %.0f s)" % g for g in gaps)); s = sorted(res, key=lambda x: -x[1].secs)[:5]; say("H the longest waits:", [(t, "%.1f s" % r.secs, r.rc) for t, r in s]); say("H not worked:", [(t, "%.1f" % (r.start - t0), tell(r)) for t, r in res if r.rc][:25])
    check("H it says 0.6.1", cmd("--version").out == "gocast 0.6.1", cmd("--version").out); r = cmd("note", "after 0.6.1"); check("H and works", r.rc == 0, tell(r)); check("H one Gocast", len(procs()) == 1, procs()); check("H no copies", len(notes()) == 4, list(notes().values())[:3] if len(notes()) < 9 else len(notes())); check("H no window came", not K.visible()); crashes("H")
def Z():
    """0.6.0 taken back: 0.6.1 with 0.5.1's code (the draft in back/), as an update."""
    for whose in ("root", ME):
        install(DMG); d = dict(BASE, fontSize=15, keepAwakeScreenOff=True, calculatorOff=True, syncNotes=True); settings(d); run("sudo", "rm", "-f", LINK); rootdir(); run("sudo", "chown", whose, "/usr/local/bin"); run("sudo", "ln", "-s", CLI, LINK)
        a = ident(cmd("note", "Z one")); cmd("note", "append", a, "with a line"); cmd("note", "Z two\n\n- item"); check("Z the command works before", "Z one" in fresh("gocast note list"), fresh("gocast note list")); before = notes(); quit_(); K.SERVE = "back"; feed(); updates("Z", "0.6.0", "0.6.1"); shot("Z-updated-" + whose)
        now = json.load(open(DATA + "/settings.json")); check("Z notes all there", notes() == before and len(before) == 2, notes()); check("Z settings kept", all(now.get(k) == v for k, v in d.items()), now); w = fresh(); check("Z the command is this one's", "0.6.1" in w, w); say("   Sockets left:", glob.glob(DATA + "/command.*"))
        K.works("rolled back", "0.6.1"); key("key code 53"); run("open", APP); time.sleep(3); shot("Z-panel-" + whose); key('keystroke "Z one"'); time.sleep(2); shot("Z-search-" + whose); key("key code 53"); key("key code 53")
        quit_(); run("open", APP); check("Z opens again", bool(wait(procs, 20))); time.sleep(3); stop(); crashes("Z")
        # A later version with the command: the link works again, or Settings puts it right.
        kept = DATA + ".kept"; shutil.rmtree(kept, ignore_errors=True); run("ditto", DATA, kept); shutil.move(APP, "/tmp/back.app"); install(DMG); shutil.rmtree(DATA, ignore_errors=True); shutil.move(kept, DATA); w = fresh("gocast note back-again"); check("Z with 0.6.0 back, the command works again", count("back-again") == 1, w); t = general("Z-settings-" + whose); check("   Settings: installed", row(t) == "Installed. Open", row(t)); stop(); shutil.rmtree(APP); shutil.move("/tmp/back.app", APP)
        by = "back" if whose == "root" else "next"; r = run("sh", by + "/install.sh", "--uninstall", stdin=subprocess.DEVNULL); check("Z install.sh of " + by + "/ --uninstall", r.returncode == 0 and not os.path.exists(APP), (r.stdout, r.stderr)); say("   the link is left:", os.path.lexists(LINK), "| told how:", "sudo rm" in r.stdout); check("   the notes stay", count("Z two") == 1)
def opened_once(dmg, name, rounds=24):
    """No data folder, 10 commands at once, round after round: how often a window shows; half of them with the CPU busy, a third with the app just copied."""
    bad, slow = [], []; install(dmg); say("   %s: %s" % (name, run("shasum", "-a", "256", dmg).stdout.split()[0][:12]))
    for i in range(rounds):
        if i % 3 == 0: install(dmg)
        else: wipe()
        textedit(); busy = [subprocess.Popen(["sh", "-c", "while :; do :; done"]) for _ in range(6 if i % 2 else 0)]
        with Watch() as w:
            with cf.ThreadPoolExecutor(10) as ex: res = list(ex.map(lambda k: cmd("note", "o%d-%d;" % (i, k)), range(10)))
            time.sleep(1.5)
        [b.kill() or b.wait() for b in busy]; slow.append("%.1f" % max(r.secs for r in res))
        if w.wins or any(r.rc for r in res) or len(notes()) != 10: bad.append((i, w.wins, len(notes()), [tell(r) for r in res if r.rc][:2]))
    say("   %s: longest per round:" % name, slow); say("   %s: %d of %d rounds with a window or a failure:" % (name, len(bad), rounds), bad); return bad
def R(): check("R after the fix: no window in any round", not opened_once(DMG, "after the fix")); crashes("R")
def S(): check("S after the fix: no window in any round", not opened_once(DMG, "after the fix")); opened_once("old/old042.dmg", "before the fix"); crashes("S")
def Y():
    """Once the window of the note is there, half a second later, what is typed goes in, the page held back for some seconds as on a slow Mac: the window that did not wait for its page, one that waited 3 s, and this one."""
    lost, res = collections.defaultdict(list), collections.defaultdict(list)
    for turn in range(3):
        for name, dmg in (("now", DMG),):
            install(dmg)
            for load in (0, 0, 2, 4, 6):
                wipe(); settings(BASE); n = ident(cmd("note", "Y note")); textedit(); quit_()
                pages = lambda: set(run("pgrep", "-f", "com.apple.WebKit.WebContent").stdout.split()); held, off = set(), threading.Event(); before = pages()
                def hold(end):
                    while time.time() < end and not off.is_set():
                        for q in pages() - before - held: run("kill", "-STOP", q); held.add(q)
                        time.sleep(.02)
                    [run("kill", "-CONT", q) for q in held]
                h = threading.Thread(target=hold, args=(time.time() + load,)); h.start()
                try:
                    t = time.time(); cmd("note", "open", n)
                    while not K.visible() and time.time() < t + 30: time.sleep(.05)
                    at = time.time() - t; time.sleep(.5); key('keystroke "typed;"'); typed = time.time() - t
                finally: h.join()
                time.sleep(3); g = notes().get(n, ""); ok = g.count("typed;") == 1; shot("Y-%d-%s-%d" % (turn, name.replace(" ", ""), load))
                res[name].append(round(at, 1)); ok or lost[name].append(load); say("Y %s, page held %d s (%d): window after %.1f s, typed by %.1f s: %s" % (name, load, len(held), at, typed, "ok" if ok else "NOT TYPED"), repr(g), ui("focus", "Gocast"))
    for name in res: say("Y %s: lost %d of %d (held %s s); window after %s" % (name, len(lost[name]), len(res[name]), lost[name], res[name]))
    check("Y now: what is typed goes in", not lost["now"], lost["now"]); crashes("Y")
def T():
    """How long until the window of note open shows, and whether what is typed at once goes in: Gocast closed, and open already; before the window waited for its page, and with it."""
    med = {}
    for dmg, name in (("old/old042.dmg", "before"), (DMG, "now"), ("old/old042.dmg", "before 2"), (DMG, "now 2")):
        install(dmg); wipe(); settings(BASE); n = ident(cmd("note", "T note")); cold, warm, lost = [], [], 0
        def shows():
            with Watch() as w:
                t = time.time(); cmd("note", "open", n)
                wait(lambda: any(float(x[0]) > t and x[2] for x in [l.rstrip("\n").split(" ", 2) for l in open("/tmp/watch")][:-1] if len(x) == 3), 15); time.sleep(.2)
                at = [float(x[0]) - t for x in [l.rstrip("\n").split(" ", 2) for l in open("/tmp/watch")][:-1] if len(x) == 3 and float(x[0]) > t and x[2]]
            return round(at[0], 2) if at else 99
        for i in range(12):
            textedit(); quit_(); cold.append(shows()); time.sleep(3); tok = "t%d;" % i; key('keystroke "%s"' % tok); time.sleep(1.2); lost += tok not in notes().get(n, "")
            key('keystroke "w" using command down'); time.sleep(1.5); warm.append(shows()); key('keystroke "w" using command down'); time.sleep(1)
        med[name] = sorted(cold)[6], sorted(warm)[6]; say("T %s: closed, median %.2f s %s; open already, median %.2f s %s; typing lost %d of 12" % (name, med[name][0], cold, med[name][1], warm, lost))
        if "now" in name: check("T %s: what is typed goes in" % name, not lost, lost)
    check("T open already: no slower", med["now"][1] < med["before"][1] + .1, med); crashes("T")
def P():
    """What is public: Homebrew, the install script, and 0.4.2 and 0.3.11 updating themselves from github.com."""
    install(DMG); want = cdhash(); wipe(); stop(); shutil.rmtree(APP)
    r = brew("install", "--cask", "xcc3641/tap/gocast"); check("P brew installs 0.6.0, the one checked", r.returncode == 0 and ver() == "0.6.0" and cdhash() == want, (ver(), cdhash(), want)); w = fresh(); check("P the command in a fresh zsh", "0.6.0" in w, w); r = brew("uninstall", "--cask", "xcc3641/tap/gocast"); check("P and removes it", not os.path.exists(APP))
    shutil.rmtree(DATA, ignore_errors=True); r = subprocess.run("curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh", shell=True, capture_output=True, text=True); say(r.stdout[-600:], r.stderr[-600:]); check("P install.sh installs 0.6.0", os.path.exists(APP) and ver() == "0.6.0" and cdhash() == want, r.returncode); stop()
    for old in ("0.5.1", "0.4.2", "0.3.11"):
        install(glob.glob("%s/*.dmg" % ({"0.5.1": "new", "0.4.2": "older2", "0.3.11": "older"}[old]))[0]); settings(BASE); updates("P", old, "0.6.0"); check("P the same build", cdhash() == want, cdhash()); r = cmd("note", "after the update"); check("P its command works", r.rc == 0 and count("after the update") == 1, tell(r)); quit_()
    crashes("P")
def cdhash(): return (re.findall(r"^CDHash=(\w+)", run("codesign", "-dvvv", APP).stderr, re.M) or ["none"])[0] if os.path.exists(APP) else "none"
FINAL = [""]
def final(p):
    """A point before may have left another build: X and C ran on H's old test 0.6.1 for a day, and said this one was at fault."""
    K.SERVE = "nothing" # H's feed would update this one to the old test 0.6.1 in the middle of a point
    if not FINAL[0]: install(DMG); FINAL[0] = cdhash()
    if cdhash() != FINAL[0]: say("   another build is here (%s): this one again" % (ver() if os.path.exists(APP) else "none")); install(DMG)
    check("%s runs on the build to publish" % p, cdhash() == FINAL[0] and ver() == "0.6.0", (ver(), cdhash(), FINAL[0]))
CLOUD = "/tmp/cloud/Gocast"
def script(s): r = run("osascript", "-e", s); return r.stdout.strip() + r.stderr.strip()
def size(w, h): return script('tell application "System Events" to tell process "Gocast" to set size of window 1 to {%d, %d}' % (w, h))
def geo(): return script('tell application "System Events" to tell process "Gocast" to get {name, position, size} of every window')
def N():
    """The notes' sync, a folder in place of iCloud Drive: what shows, and what is typed around it."""
    say("   displays:", run("system_profiler", "SPDisplaysDataType").stdout[-700:]); say("   retina:", run("./hidpi").stdout.strip())
    up = lambda: (run("open", "-g", "--env", "GOCAST_ICLOUD=" + CLOUD, APP, "--args", "--relaunched"), wait(procs, 20), wait(lambda: cmd("note", "list").rc == 0, 20))
    words = {"en": ("Sync", "Open Other Copy", "Settings"), "zh": ("\u540c\u6b65", "\u6253\u5f00\u53e6\u4e00\u4efd", "\u8bbe\u7f6e")}
    # A light desktop, for the windows' shadows to be seen.
    import zlib, struct
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    open("/tmp/light.png", "wb").write(b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", 1024, 768, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress((b"\0" + bytes((214, 224, 236)) * 1024) * 768)) + part(b"IEND", b""))
    say("   desktop:", script('tell application "System Events" to set picture of every desktop to "/tmp/light.png"')); time.sleep(2)
    for lang, dark in (("zh", False), ("zh", True), ("en", False)):
        tag = lang + ("-dark" if dark else ""); script('tell application "System Events" to tell appearance preferences to set dark mode to %s' % str(dark).lower())
        wipe(); shutil.rmtree("/tmp/cloud", ignore_errors=True); os.makedirs("/tmp/cloud"); settings(dict(BASE, syncNotes=False)); run("defaults", "write", "com.hugo.gocast", "AppleLanguages", "-array", "zh-Hans" if lang == "zh" else "en")
        up(); zh = lang == "zh"
        body = "\n".join(("\u7b2c %d \u884c\uff0c\u8fd9\u91cc\u5199\u4e86\u4e00\u4e9b\u5b57\u3002" if zh else "Line %d, with some words in it.") % i for i in range(1, 31))
        nid = lambda r: re.search(r"\d{4}-\d\d-\d\d-\d{6}\S*", r.out)[0]; n = nid(cmd("note", ("\u5468\u4f1a\u8bb0\u5f55\n" if zh else "Weekly meeting\n") + body))
        for i in range(24): cmd("note", ("\u6d4b\u8bd5\u7b14\u8bb0 %d\n\u4e00\u53e5\u8bdd\u3002" if zh else "Test note %d\nA sentence.") % i)
        quit_(); settings(dict(BASE, syncNotes=True)); up(); ok = wait(lambda: len(glob.glob(CLOUD + "/*.md")) == 25, 60); check("N %s: 25 notes in the folder" % tag, bool(ok), len(glob.glob(CLOUD + "/*.md"))); time.sleep(5); check("N %s: its copy of before" % tag, len(glob.glob(DATA + "/notes-backup-*")) == 1)
        quit_(); p, c = NOTES + "/%s.md" % n, CLOUD + "/%s.md" % n; t = open(p).read()
        open(p, "w").write(t + ("\n\u8fd9\u53f0\u52a0\u7684" if zh else "\nadded here")); time.sleep(1.2); open(c, "w").write(t + ("\n\u53e6\u4e00\u53f0\u52a0\u7684" if zh else "\nadded elsewhere"))
        up(); two = wait(lambda: len(notes()) == 26, 40); check("N %s: both kept" % tag, bool(two), len(notes())); time.sleep(2); cmd("note", "open", n); time.sleep(3); say("  ", geo()); shot("N-%s-1-banner" % tag)
        key('keystroke "typed sentence. "'); other = words[lang][1]; r = ui("press", "Gocast", other); say("   other copy:", r); time.sleep(1.5); shot("N-%s-2-other" % tag); r = ui("press", "Gocast", other); time.sleep(1.5); key('keystroke "and more. "'); time.sleep(1.5); shot("N-%s-3-back" % tag)
        g = notes(); check("N %s: what was typed is there, once and whole" % tag, sum(x.count("typed sentence. ") for x in g.values()) == 1 and "typed sentence. " in g[n] and sum(x.count("and more. ") for x in g.values()) == 1, [x[-90:] for x in (g[n],)]); check("N %s: no more notes" % tag, len(g) == 26, len(g))
        say("   smallest:", size(360, 240), geo()); time.sleep(1.5); shot("N-%s-4-small" % tag); key('key code 125 using command down'); key('keystroke "last line. "'); time.sleep(1); shot("N-%s-4b-small-end" % tag); key('key code 126 using command down'); time.sleep(1); shot("N-%s-5-small-top" % tag); key('keystroke "p" using command down'); time.sleep(2); shot("N-%s-6-small-list" % tag); key('key code 53'); say("   larger:", size(480, 420), geo()); time.sleep(1); key('keystroke "p" using command down'); time.sleep(2); shot("N-%s-7-list" % tag); key('key code 53'); time.sleep(1); key('key code 125 using command down'); time.sleep(1); shot("N-%s-7b-end" % tag); say("   closed:", ui("press", "Gocast", {"zh": "\u5173\u95ed", "en": "Dismiss"}[lang], "last")); time.sleep(1); shot("N-%s-7c-closed" % tag)
        key('keystroke "w" using command down'); time.sleep(1); cloud = lambda: sorted(open(x).read() for x in glob.glob(CLOUD + "/*.md")); check("N %s: the folder has what is here" % tag, bool(wait(lambda: cloud() == sorted(notes().values()), 40)), (len(cloud()), len(notes())))
        textedit(); run("open", APP); time.sleep(3)
        if not K.visible(): K.panel(); time.sleep(1)
        key('keystroke "," using command down'); time.sleep(3); say("   Notes tab:", ui("press", "Gocast", words[lang][0])); time.sleep(2); run("osascript", "-e", 'tell application "System Events" to set visible of process "TextEdit" to false'); time.sleep(1); shot("N-%s-8-settings" % tag); say(ui("tree", "Gocast")[:2500])
        quit_(); run("defaults", "delete", "com.hugo.gocast", "AppleLanguages")
    # No iCloud on this Mac: it says so, the notes stay, and nothing else suffers.
    wipe(); settings(dict(BASE, syncNotes=True)); run("open", "-g", APP, "--args", "--relaunched"); wait(procs, 20); r = cmd("note", "no iCloud here"); time.sleep(8); check("N without iCloud: notes work", r.rc == 0 and count("no iCloud here") == 1, tell(r)); cmd("note", "open", nid(r)); time.sleep(3); shot("N-no-icloud-1-note"); say(ui("tree", "Gocast")[:1500]); key('keystroke "w" using command down'); time.sleep(1); textedit(); run("open", APP); time.sleep(3)
    if not K.visible(): K.panel(); time.sleep(1)
    key('keystroke "," using command down'); time.sleep(3); ui("press", "Gocast", "Sync"); time.sleep(2); run("osascript", "-e", 'tell application "System Events" to set visible of process "TextEdit" to false'); time.sleep(1); shot("N-no-icloud-2-settings"); crashes("N")
def M():
    """What is new in 0.6.0: the close button of the notes, the mark of the other copy, and the window's line beside the page."""
    zh = lambda s: s.encode().decode("unicode_escape"); CLOSE = zh("\\u5173\\u95ed"); MARK = zh("\\u53e6\\u4e00\\u4efd")
    def dot(): # its middle on the screen
        m = re.search(r"\(([\d.-]+), ([\d.-]+), ([\d.-]+), ([\d.-]+)\)", ui("at", "Gocast", CLOSE, "first")); x, y, w, h = map(float, m.groups()); return x + w / 2, y + h / 2
    def away(): ui("move", "5", "700"); time.sleep(.6)
    def rows(): return [l.strip() for l in ui("tree", "Gocast").splitlines() if MARK in l and zh("\\u6253\\u5f00") + MARK not in l]
    up = lambda cloud: (run("open", "-g", *(["--env", "GOCAST_ICLOUD=" + CLOUD] if cloud else []), APP, "--args", "--relaunched"), wait(procs, 20), wait(lambda: cmd("note", "list").rc == 0, 20))
    nid = lambda r: re.search(r"\d{4}-\d\d-\d\d-\d{6}\S*", r.out)[0]; say("   retina:", run("./hidpi").stdout.strip()); light()
    body = "\n".join(zh("\\u7b2c %d \\u884c\\uff0c\\u8fd9\\u91cc\\u5199\\u4e86\\u4e00\\u4e9b\\u5b57\\u3002") % i for i in range(1, 31))
    run("defaults", "write", "com.hugo.gocast", "AppleLanguages", "-array", "zh-Hans")
    for dark in (False, True):
        tag = "dark" if dark else "light"; script('tell application "System Events" to tell appearance preferences to set dark mode to %s' % str(dark).lower())
        # Two copies kept, the capsule closed: the mark stays until the titles differ.
        wipe(); shutil.rmtree("/tmp/cloud", ignore_errors=True); os.makedirs("/tmp/cloud"); settings(dict(BASE, syncNotes=False)); up(True); n = nid(cmd("note", zh("\\u5468\\u4f1a\\u8bb0\\u5f55\n") + body)); cmd("note", zh("\\u8d2d\\u7269\\u6e05\\u5355\n\\u725b\\u5976")); cmd("note", zh("\\u8bfb\\u4e66\n\\u4e00\\u53e5\\u8bdd"))
        quit_(); settings(dict(BASE, syncNotes=True)); up(True); wait(lambda: len(glob.glob(CLOUD + "/*.md")) == 3, 60); time.sleep(4); quit_(); p, c = NOTES + "/%s.md" % n, CLOUD + "/%s.md" % n; was = open(p).read(); open(p, "w").write(was + zh("\n\\u8fd9\\u53f0\\u52a0\\u7684")); time.sleep(1.2); open(c, "w").write(was + zh("\n\\u53e6\\u4e00\\u53f0\\u52a0\\u7684"))
        up(True); check("M %s: both kept" % tag, bool(wait(lambda: len(notes()) == 4, 40)), len(notes())); time.sleep(2); cmd("note", "open", n); time.sleep(3); away(); say("  ", geo(), ui("at", "Gocast", CLOSE, "first")); shot("M-%s-1-open" % tag)
        key('keystroke "p" using command down'); time.sleep(2); r = rows(); check("M %s: the mark is in the list" % tag, bool(r), r); shot("M-%s-2-list" % tag); key("key code 53"); time.sleep(1)
        say("   the capsule closed:", ui("press", "Gocast", CLOSE, "last")); time.sleep(1); check("M %s: that leaves the window open" % tag, bool(K.visible())); key('keystroke "p" using command down'); time.sleep(2); r = rows(); check("M %s: closed, the mark stays" % tag, bool(r), r); shot("M-%s-3-list-closed" % tag); key("key code 53"); time.sleep(1)
        key('key code 126 using command down'); key('keystroke "new "'); time.sleep(3); key('keystroke "p" using command down'); time.sleep(2); r = rows(); check("M %s: the titles differ, no mark" % tag, not r, r); shot("M-%s-4-list-renamed" % tag); key("key code 53"); time.sleep(1)
        # The close button: as it is in front and behind, the pointer over it, and a click there.
        key('key code 125 using command down'); x, y = dot(); ui("move", str(x), str(y)); time.sleep(.8); shot("M-%s-5-over" % tag); away(); key('keystroke "last words; "'); ui("click", str(x), str(y)); gone = wait(lambda: not K.visible(), 3); check("M %s: a click closes it" % tag, bool(gone), K.windows()); time.sleep(1); check("M %s: what was just typed is there" % tag, count("last words; ") == 1); check("M %s: Gocast runs on" % tag, len(procs()) == 1)
        cmd("note", "open", n); time.sleep(2); away(); check("M %s: it opens again" % tag, bool(K.visible())); textedit(); ui("click", "110", "330"); time.sleep(.5); key('keystroke "to TextEdit "'); away(); check("M %s: the keys go to the other app" % tag, count("to TextEdit") == 0); shot("M-%s-6-behind" % tag); say("   front:", ui("front"), "| visible:", len(K.visible()))
        x, y = dot(); ui("move", str(x), str(y)); time.sleep(.8); shot("M-%s-7-behind-over" % tag); ui("click", str(x), str(y)); check("M %s: another app in front, the first click closes it" % tag, bool(wait(lambda: not K.visible(), 3)), K.windows()); time.sleep(.5); check("M %s: that app stays in front" % tag, ui("front") == "TextEdit", ui("front"))
        cmd("note", "open", n); time.sleep(2); away(); key('keystroke "p" using command down'); time.sleep(1.5); ui("click", str(x), str(y)); time.sleep(1.5); say("   clicked with the list open:", len(K.visible()), "windows, notes", len(notes())); shot("M-%s-8-list-click" % tag); check("M %s: with the list open too" % tag, not K.visible(), K.windows())
        cmd("note", "open", n); time.sleep(2); check("M %s: and back again" % tag, bool(K.visible())); key('keystroke "here; "'); time.sleep(2); check("M %s: typing goes in" % tag, count("here; ") == 1); key('keystroke "w" using command down')
        # The sync stopped: its icon beside the button, and the line along the whole edge.
        wipe(); settings(dict(BASE, syncNotes=True)); up(False); n = nid(cmd("note", zh("\\u5468\\u4f1a\\u8bb0\\u5f55\n") + body)); time.sleep(8); cmd("note", "open", n); time.sleep(3); away(); shot("M-%s-9-stopped" % tag); say("   smallest:", size(360, 240), geo()); time.sleep(1.5); shot("M-%s-10-stopped-small" % tag)
        x, y = dot(); ui("click", str(x), str(y)); check("M %s: stopped and smallest, a click closes it" % tag, bool(wait(lambda: not K.visible(), 3)), K.windows())
    quit_(); run("defaults", "delete", "com.hugo.gocast", "AppleLanguages"); crashes("M")
def U():
    """What is new in 0.6.0: the settings window, every page, and the sync of settings and presets between two data folders, one after the other."""
    U8 = lambda x: x.encode().decode("unicode_escape")
    PAGES = {"zh": [U8(x) for x in ("\\u641c\\u7d22\\u4e0e\\u5feb\\u6377\\u952e", "\\u60ac\\u6d6e\\u7ec8\\u7aef", "\\u526a\\u8d34\\u677f", "\\u540c\\u6b65", "\\u901a\\u7528")], "en": ["Search & Shortcuts", "Floating Terminal", "Clipboard", "Sync", "General"]}
    up = lambda: (run("open", "-g", "--env", "GOCAST_ICLOUD=" + CLOUD, APP, "--args", "--relaunched"), wait(procs, 20), wait(lambda: cmd("note", "list").rc == 0, 20))
    def prefs():
        textedit(); run("open", APP); time.sleep(3)
        if not K.visible(): K.panel(); time.sleep(1)
        key('keystroke "," using command down'); time.sleep(3); run("osascript", "-e", 'tell application "System Events" to set visible of process "TextEdit" to false'); time.sleep(1)
    P = lambda i, n, c, **e: {"id": i, "name": n, "dir": os.path.expanduser("~"), "command": c, **({"env": e} if e else {})}
    def one(name, sets, pres): # a Mac's data folder
        d = "/tmp/mac-" + name; shutil.rmtree(d, ignore_errors=True); os.makedirs(d, 0o700); json.dump(sets, open(d + "/settings.json", "w")); json.dump({"presets": pres}, open(d + "/presets.json", "w")); return d
    def on(d): quit_() if procs() else None; stop(); shutil.rmtree(DATA, ignore_errors=True); run("ditto", d, DATA); up()
    def off(d): quit_(); shutil.rmtree(d, ignore_errors=True); run("ditto", DATA, d)
    got = lambda f: json.load(open(DATA + "/" + f)); files = lambda: "\n".join(open(f, errors="replace").read() for d, _, fs in os.walk(CLOUD) for f in (os.path.join(d, n) for n in fs))
    script('tell application "System Events" to tell appearance preferences to set dark mode to false'); shutil.rmtree("/tmp/cloud", ignore_errors=True); os.makedirs("/tmp/cloud")
    a = one("a", dict(BASE, syncSettings=True, fontSize=15, appHotkeys={"com.apple.Calculator": "Ctrl+Alt+K"}), [P("one", "One", "echo one", TOKEN="SECRET-A")]); b = one("b", dict(BASE, syncSettings=True, fontSize=12), [P("two", "Two", "echo two", KEY="SECRET-B")])
    on(a); check("U the settings are in the folder", bool(wait(lambda: "echo one" in files(), 40)), files()[:300]); check("U its copy of before", len(glob.glob(DATA + "/settings-backup-*")) == 1); time.sleep(4); off(a)
    on(b); ok = wait(lambda: got("settings.json").get("fontSize") == 15 and {p["name"] for p in got("presets.json")["presets"]} == {"One", "Two"}, 40); check("U the other has both presets, and iCloud's settings", bool(ok), (got("settings.json"), got("presets.json"))); check("U and the shortcut of an app", got("settings.json").get("appHotkeys") == {"com.apple.Calculator": "Ctrl+Alt+K"}); check("U no value came with it", "SECRET-A" not in open(DATA + "/presets.json").read()); check("U its own is there", "SECRET-B" in open(DATA + "/presets.json").read()); time.sleep(6)
    check("U no value in the folder", "echo two" in files() and "SECRET" not in files(), files()[:1500]); check("U nothing ran by itself", not hosts(), hosts()); prefs(); ui("press", "Gocast", "Sync"); time.sleep(2); shot("U-joined"); say(ui("tree", "Gocast")[:2500]); off(b)
    on(a); ok = wait(lambda: {p["name"] for p in got("presets.json")["presets"]} == {"One", "Two"}, 40); check("U the first has both too", bool(ok), got("presets.json")); check("U its value still there", "SECRET-A" in open(DATA + "/presets.json").read()); off(a); crashes("U")
    for lang, dark in (("zh", False), ("zh", True), ("en", False)):
        tag = lang + ("-dark" if dark else ""); script('tell application "System Events" to tell appearance preferences to set dark mode to %s' % str(dark).lower()); run("defaults", "write", "com.hugo.gocast", "AppleLanguages", "-array", "zh-Hans" if lang == "zh" else "en"); on(a); prefs()
        for i, page in enumerate(PAGES[lang]):
            r = ui("press", "Gocast", page); check("U %s: the page %d opens" % (tag, i), r[:1].isdigit(), r); time.sleep(1.5); shot("U-%s-%d" % (tag, i)); ui("scroll", "600", "400", "-30"); time.sleep(1); shot("U-%s-%d-end" % (tag, i)); ui("scroll", "600", "400", "60")
        r = ui("press", "Gocast", "Gocast"); time.sleep(1.5); shot("U-%s-about" % tag); off(a); crashes("U " + tag)
    run("defaults", "delete", "com.hugo.gocast", "AppleLanguages"); script('tell application "System Events" to tell appearance preferences to set dark mode to false')
def O():
    """Each window opened once and used: search and the terminal (works), the clipboard's history, a note."""
    quit_() if procs() else None; stop(); shutil.rmtree(DATA, ignore_errors=True); settings(dict(BASE, clipboardShortcut="Ctrl+Alt+V")); run("open", APP, "--args", "--relaunched"); K.works("O", "0.6.0"); textedit()
    for t in ("first copied words", "second copied words"): subprocess.run(["pbcopy"], input=t, text=True); time.sleep(2.5)
    key("key code 9 using {control down, option down}"); time.sleep(2); t = ui("tree", "Gocast"); shot("O-clipboard"); check("O the clipboard's history has both", "first copied words" in t and "second copied words" in t, t[:1500])
    key('keystroke "first"'); time.sleep(1.5); t = ui("tree", "Gocast"); check("O and finds one", "first copied words" in t, t[:600]); key("key code 53"); key("key code 53"); time.sleep(1)
    i = ident(cmd("note", "O a note")); cmd("note", "open", i); time.sleep(3); key('keystroke "typed here "'); time.sleep(2); shot("O-note"); check("O the note takes what is typed", count("typed here") == 1, notes()); key('keystroke "w" using command down'); time.sleep(1); check("O its window closes", not K.visible(), K.windows()); crashes("O")
def light():
    """A light desktop, for the windows' shadows to be seen."""
    import zlib, struct
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    open("/tmp/light.png", "wb").write(b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", 1024, 768, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress((b"\0" + bytes((214, 224, 236)) * 1024) * 768)) + part(b"IEND", b""))
    say("   desktop:", script('tell application "System Events" to set picture of every desktop to "/tmp/light.png"')); time.sleep(2)
if __name__ == "__main__":
    say("macOS", mac, sys.argv[1])
    for p in sys.argv[1]:
        say("=== " + p)
        try:
            if p not in "GHRSTYP": final(p)
            globals()[p]()
            if p in "XCDBEIYNMUO": check("%s ran on it to its end" % p, cdhash() == FINAL[0] or p == "Y", (ver(), cdhash()))
        except Exception: shot("error-" + p); check(p + " ran to the end", False, traceback.format_exc())
    say("FAILED: %s" % fails if fails else "ALL OK"); sys.exit(bool(fails))
