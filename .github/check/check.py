"""What the groups (groups.py) share: the packages, Gocast itself, its windows, keys, and a stand-in for github.com."""
import functools, glob, hashlib, http.server, json, os, plistlib, re, shutil, signal, ssl, subprocess, threading, time

APP = "/Applications/Gocast.app"
CLI = APP + "/Contents/Resources/bin/gocast"
DATA = os.path.expanduser("~/Library/Application Support/com.hugo.gocast")
NOTES = DATA + "/Notes"
LOGS = os.path.expanduser("~/Library/Logs/Gocast")
CLOUD = "/tmp/cloud/Gocast"  # in place of iCloud Drive
REPO = "xcc3641/gocast"
BASE = {"spotlightChecked": True, "terminalShortcut": "Ctrl+Alt+T", "clipboardShortcut": "Ctrl+Alt+V"}

began = time.time()
fails, crashed = [], set()
GROUP = [""]  # the one running


def say(*a):
    print("%6.1f" % (time.time() - began), *a, flush=True)


def check(what, ok, detail=""):
    say("ok  " if ok else "FAIL", what, "" if detail == "" else "- %s" % (detail,))
    if not ok:
        fails.append(what)
    return bool(ok)


def wait(fn, secs=20):
    end = time.time() + secs
    while True:
        v = fn()
        if v or time.time() > end:
            return v
        time.sleep(.2)


def until(what, fn, secs=20, detail=lambda: ""):
    """Checks that fn comes true in time."""
    ok = wait(fn, secs)
    return check(what, ok, "" if ok else detail())


def run(*a, **k):
    return subprocess.run(a, capture_output=True, text=True, **k)


def ui(*a):
    return run("./ui", *a).stdout.strip()


def script(s):
    r = run("osascript", "-e", s)
    return (r.stdout + r.stderr).strip()


def key(s):
    """keystroke "text", or key code 36 using command down."""
    script('tell application "System Events" to ' + s)
    time.sleep(.5)


def shot(name):
    mac = run("sw_vers", "-productVersion").stdout.split(".")[0]
    os.makedirs("shots", exist_ok=True)
    run("screencapture", "-x", "shots/%s-%s-%s.png" % (GROUP[0], name, mac))
    say("shot", name)


# The packages: to is the one checked, from the one before it, back one with a higher number.

def missing(since):
    """What the release to check still lacks, its files uploaded after since; None once it is whole."""
    tag = os.environ["TO"]
    r = run("gh", "release", "view", tag, "-R", REPO, "--json", "assets")
    if r.returncode:
        return "%s is not there: %s" % (tag, r.stderr.strip())
    new = {a["name"]: a for a in json.loads(r.stdout)["assets"] if a["createdAt"] > since and a["state"] == "uploaded"}
    for name in ("SHA256SUMS", "update-darwin-arm64.json"):
        if name not in new:
            return "%s has no new %s" % (tag, name)
    r = run("gh", "release", "download", tag, "-R", REPO, "-p", "SHA256SUMS", "-O", "-")
    sums = dict(reversed(l.split()) for l in r.stdout.splitlines())
    lacks = [n for n, s in sums.items() if n not in new or new[n]["digest"] != "sha256:" + s]
    dmgs = [n for n in sums if n.endswith(".dmg")]
    if lacks or not dmgs:
        return "%s has no new %s as SHA256SUMS says" % (tag, lacks or "disk image")
    # The build uploads all of it before the disk image is notarized, and this again after.
    r = run("gh", "release", "download", tag, "-R", REPO, "-D", "to", "-p", dmgs[0], "--clobber")
    if r.returncode or run("xcrun", "stapler", "validate", "to/" + dmgs[0]).returncode:
        return "the disk image of %s is not notarized yet" % tag


def await_package(minutes=15):
    """Waits for the package, whose build began about when this run did. An older draft is not taken for it."""
    since = run("gh", "api", "repos/%s/actions/runs/%s" % (REPO, os.environ["GITHUB_RUN_ID"]), "-q", ".created_at").stdout.strip()
    assert since, "when did this run begin?"
    end, last = time.time() + 60 * minutes, ""
    while True:
        lacks = missing(since)
        if not lacks:
            say("the package is there, uploaded after", since)
            return
        if lacks != last:
            say("waiting:", lacks)
            last = lacks
        if time.time() > end:
            raise SystemExit("Gave up after %d minutes: %s. Start the check again once it is uploaded." % (minutes, lacks))
        time.sleep(10)


@functools.cache
def fetch(which, *names):
    """Downloads these files of a release, once, and checks their sums."""
    ask = [x for n in (*names, "SHA256SUMS") for x in ("-p", n)]
    r = run("gh", "release", "download", os.environ[which.upper()], "-R", REPO, "-D", which, "--skip-existing", *ask)
    assert r.returncode == 0, r.stderr
    sums = dict(reversed(l.split()) for l in open(which + "/SHA256SUMS"))
    for f in os.listdir(which):
        if f in sums:
            check("%s: the sum of %s" % (which, f), hashlib.sha256(open(which + "/" + f, "rb").read()).hexdigest() == sums[f])


@functools.cache
def image(which):
    """The app in the package's disk image, which stays open."""
    fetch(which, "*.dmg")
    at = "/tmp/image-" + which
    r = run("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", at, glob.glob(which + "/*.dmg")[0])
    assert r.returncode == 0, r.stderr
    return at + "/Gocast.app"


def version(app=APP):
    """An app's version, or a package's: to, from, back."""
    if app in ("to", "from", "back"):
        app = image(app)
    try:
        return plistlib.load(open(app + "/Contents/Info.plist", "rb"))["CFBundleShortVersionString"]
    except FileNotFoundError:
        return None  # an update is putting another in its place


def install(which):
    """The package's app in place, with no data."""
    app = image(which)
    quit_()
    for p in [APP, DATA, *staged()]:
        shutil.rmtree(p, ignore_errors=True)
    run("ditto", app, APP)


# Gocast.

def pids():
    """Gocast's own, without its terminals' process."""
    lines = run("ps", "-axww", "-o", "pid=,args=").stdout.splitlines()
    return [int(l.split()[0]) for l in lines if "/Gocast.app/Contents/MacOS/Gocast" in l and "--terminal-host" not in l]


def hosts():
    return [int(p) for p in run("pgrep", "-f", "Gocast.app/.*--terminal-host").stdout.split()]


def staged():
    return glob.glob("/Applications/.Gocast*")


def settings(**more):
    """settings.json as a user has it, updates looked for just now: none comes in the middle of a check."""
    os.makedirs(DATA, 0o700, exist_ok=True)
    now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    json.dump({**BASE, "updatesCheckedAt": now, **more}, open(DATA + "/settings.json", "w"))


def start(locale="en", **env):
    """Opens it as at login, without a window."""
    LOCALE[0] = env["MYGO_LOCALE"] = locale
    run("open", "-g", *[x for k, v in env.items() for x in ("--env", k + "=" + v)], APP, "--args", "--relaunched")
    return until("it runs", lambda: pids() and cmd("note", "list").returncode == 0)


def quit_():
    """As its Quit does; else by a signal, which is a failure."""
    if pids():
        ui("quit")
        if not until("it quits", lambda: not pids()):
            [os.kill(p, signal.SIGKILL) for p in pids()]
    [os.kill(p, signal.SIGTERM) for p in hosts()]


def gocast_log():
    try:
        return open(LOGS + "/gocast.log", errors="replace").read()
    except FileNotFoundError:
        return ""


def reset():
    """As if Gocast was never here: what the group before left is gone."""
    quit_()
    run("killall", "TextEdit")
    if os.path.exists(CLOUD):
        os.chmod(CLOUD, 0o700)
    for d in (APP, DATA, "/tmp/cloud", LOGS):
        shutil.rmtree(d, ignore_errors=True)


def crashes():
    found = {p for d in ("~", "") for p in glob.glob(os.path.expanduser(d + "/Library/Logs/DiagnosticReports/Gocast*"))}
    check("no crash report", not found - crashed, found - crashed)
    for p in found - crashed:
        print(open(p, errors="replace").read()[:6000])
    crashed.update(found)


def cmd(*a):
    """The gocast command."""
    return run(CLI, *a, timeout=60)


def note(text):
    """A new note's ID."""
    return re.search(r"\d{4}-\d\d-\d\d-\d{6}\S*", cmd("note", text).stdout)[0]


def notes(folder=NOTES):
    return {os.path.basename(p)[:-3]: open(p, encoding="utf-8").read() for p in glob.glob(folder + "/*.md")}


def count(text):
    return sum(t.count(text) for t in notes().values())


# Its windows.

def windows():
    return ui("windows").splitlines()


def panel():
    """The search panel, as when Gocast is opened while it runs."""
    subprocess.Popen([APP + "/Contents/MacOS/Gocast"])
    return until("the search panel shows", windows)


def press(label, secs=10):
    return until("press " + label, lambda: ui("press", label), secs, lambda: ui("tree")[:3000])


def shows(text, secs=15):
    return until("it shows " + text, lambda: text in ui("tree"), secs, lambda: ui("tree")[:3000])


def close(how="key code 53"):
    """Closes its window; the search panel takes a second Esc, with text in it."""
    for _ in range(3):
        key(how)
        if wait(lambda: not windows(), 1):
            break
    check("its window closes", not windows(), windows())


def open_note(i):
    cmd("note", "open", i)
    until("the note's window shows", windows)
    time.sleep(1)  # its text takes the keyboard


def open_settings():
    panel()
    key('keystroke "," using command down')
    return shows(label("pageSync"))


LOCALE = ["en"]


def label(name):
    """A text of the app's, in the language it was started in."""
    return json.load(open("locales/%s.json" % LOCALE[0]))[name]


def textedit():
    """Another app in front."""
    open("/tmp/a.txt", "w").write("the user writes here\n")
    run("open", "-a", "TextEdit", "/tmp/a.txt")
    wait(lambda: ui("front") == "TextEdit")


def works():
    """It is up: the search finds an app, a terminal opens and runs what is typed."""
    was = pids()
    panel()
    key('keystroke "saf"')
    shows("Safari")
    shot("search")
    close()
    key("key code 17 using {control down, option down}")
    until("a terminal opens", lambda: hosts() and windows())
    time.sleep(2)  # its shell starts
    run("rm", "-f", "/tmp/typed")
    key('keystroke "echo $((40+2)) > /tmp/typed"')
    key("key code 36")
    until("the terminal runs what is typed", lambda: os.path.exists("/tmp/typed") and open("/tmp/typed").read() == "42\n")
    shot("terminal")
    close("key code 17 using {control down, option down}")
    check("it is the same process still", pids() == was and len(was) == 1, (was, pids()))


# A stand-in for github.com, for Gocast alone: its latest release is the package given.

served = []  # the package given, last


def feed(which):
    fetch(which, "*")
    served.append(which)
    if len(served) > 1:
        return

    class Feed(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            f = served[-1] + "/" + os.path.basename(self.path)
            say("   asked for", self.path)
            if not self.path.startswith("/%s/releases/" % REPO) or not os.path.isfile(f):
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Length", str(os.path.getsize(f)))
            self.end_headers()
            shutil.copyfileobj(open(f, "rb"), self.wfile)

        def log_message(self, *a):
            pass

    # A certificate for github.com that this Mac trusts, and its name and port led here.
    subprocess.run("""
        openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/k.pem -out /tmp/c.pem -days 30 -subj /CN=github.com \
            -addext subjectAltName=DNS:github.com -addext extendedKeyUsage=serverAuth
        sudo security authorizationdb write com.apple.trust-settings.admin allow
        sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain /tmp/c.pem
        echo '127.0.0.1 github.com' | sudo tee -a /etc/hosts
        sudo dscacheutil -flushcache
        sudo killall -HUP mDNSResponder
        echo 'rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port 443 -> 127.0.0.1 port 8443' | sudo pfctl -ef -
        """, shell=True, capture_output=True)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 8443), Feed)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("/tmp/c.pem", "/tmp/k.pem")
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    url = "https://github.com/%s/releases/latest/download/update-darwin-arm64.json" % REPO
    r = run("curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}", url)
    assert r.stdout == "200", r


def unfeed():
    """github.com is itself again."""
    subprocess.run("sudo pfctl -d; sudo sed -i '' '/127.0.0.1 github.com/d' /etc/hosts; sudo dscacheutil -flushcache",
                   shell=True, capture_output=True)
