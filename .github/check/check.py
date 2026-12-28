"""Gocast's release, opened on a fresh Mac: a clean install, and 0.3.11 updating to it."""
import glob, http.server, os, plistlib, shutil, signal, ssl, subprocess, sys, threading, time, json
NEW, OLD = "0.4.0", "0.3.11"
APP = "/Applications/Gocast.app"; DATA = os.path.expanduser("~/Library/Application Support/com.hugo.gocast")
T0 = time.time(); os.makedirs("shots", exist_ok=True); fails = []; seen = []
mac = subprocess.run(["sw_vers", "-productVersion"], capture_output=True, text=True).stdout.strip()
def say(*a): print("%6.1f" % (time.time() - T0), *a, flush=True)
def check(what, ok, d=""):
    say("ok  " if ok else "FAIL", what, "" if d == "" else "— %s" % (d,))
    if not ok: fails.append(what)
    return ok
def run(*a, **k): return subprocess.run(a, capture_output=True, text=True, **k)
def procs(): # Gocast's own, not its terminal host
    r = []
    for l in run("ps", "-axww", "-o", "pid=,args=").stdout.splitlines():
        p, c = l.split(None, 1)
        if c.startswith(APP + "/Contents/MacOS/Gocast") and "--terminal-host" not in c: r.append((int(p), c))
    return r
def hosts(): return [l for l in run("ps", "-axww", "-o", "pid=,args=").stdout.splitlines() if "Gocast.app" in l and "--terminal-host" in l]
def ver(): return plistlib.load(open(APP + "/Contents/Info.plist", "rb"))["CFBundleShortVersionString"]
def wait(fn, secs):
    end = time.time() + secs
    while time.time() < end:
        v = fn()
        if v: return v
        time.sleep(.3)
def shot(name):
    n = "shots/%s-%s-%s.png" % (mac, sys.argv[1], name); run("screencapture", "-x", n); say("shot", n, os.path.getsize(n) if os.path.exists(n) else "none")
def windows(): return [l.split() for l in run("./windows", "Gocast").stdout.splitlines()]
def visible(): return [w for w in windows() if w[2] == "1" and float(w[3]) > .5 and float(w[4]) > 300]
def reports(): return [p for d in ("~/Library/Logs/DiagnosticReports", "/Library/Logs/DiagnosticReports") for p in glob.glob(os.path.expanduser(d) + "/Gocast*") if p not in seen]
def crashes(label):
    r = reports(); seen.extend(r); check(label + ": no crash report", not r, r)
    for p in r: print(open(p, errors="replace").read()[:6000])
def stop():
    for p, _ in procs(): os.kill(p, signal.SIGTERM)
    ok = wait(lambda: not procs(), 20)
    for l in hosts(): os.kill(int(l.split()[0]), signal.SIGTERM)
    return ok is not None
def install(dmg):
    stop(); shutil.rmtree(APP, ignore_errors=True); shutil.rmtree(DATA, ignore_errors=True)
    r = run("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", "/tmp/m", dmg); assert r.returncode == 0, r.stderr
    run("ditto", "/tmp/m/Gocast.app", APP); run("hdiutil", "detach", "/tmp/m")
def settings(d):
    os.makedirs(DATA, 0o700, exist_ok=True); json.dump(d, open(DATA + "/settings.json", "w"))
def works(label):
    """It runs, shows the search panel when opened again, opens a terminal, and stays up."""
    p = wait(procs, 20)
    if not check(label + ": it runs", bool(p) and len(p) == 1, p): crashes(label); return
    check(label + ": it is " + NEW, ver() == NEW, ver()); pid = p[0][0]
    time.sleep(5); check(label + ": still running 5 s later", [q[0] for q in procs()] == [pid], procs())
    if not visible():
        run("open", APP); time.sleep(2); say("   opened while it runs:", len(visible()), "windows")
        if not visible(): subprocess.Popen([APP + "/Contents/MacOS/Gocast"]); time.sleep(2)
    check(label + ": the search panel shows", bool(visible()), windows()); shot("panel")
    k = run("osascript", "-e", 'tell application "System Events" to keystroke "saf"'); say("   typing:", k.returncode, k.stderr.strip()); time.sleep(2); shot("typed")
    k = run("osascript", "-e", 'tell application "System Events" to key code 53'); time.sleep(.5); run("osascript", "-e", 'tell application "System Events" to key code 53'); time.sleep(1)
    first = label == "clean install" # its Settings are open, and the terminal's shortcut is the default one
    k = run("osascript", "-e", 'tell application "System Events" to key code 50 using control down' if first else 'tell application "System Events" to key code 17 using {control down, option down}'); time.sleep(5)
    if k.returncode == 0: check(label + ": a terminal opens", bool(hosts()), hosts())
    else: say("   no keys here:", k.stderr.strip())
    shot("terminal"); say("   windows:", windows())
    time.sleep(15); check(label + ": still running", [q[0] for q in procs()] == [pid], procs()); crashes(label)
    log = DATA + "/terminal-host.log"
    if os.path.exists(log): print(open(log).read()[-1500:])
class Feed(http.server.BaseHTTPRequestHandler):
    """github.com, for Gocast alone: its latest release is the draft."""
    def do_GET(s):
        a, b = "/xcc3641/gocast/releases/latest/download/", "/xcc3641/gocast/releases/download/v%s/" % NEW
        n = s.path[len(a):] if s.path.startswith(a) else s.path[len(b):] if s.path.startswith(b) else ""
        f = "new/" + os.path.basename(n); say("   asked for", s.path)
        if not n or not os.path.isfile(f): s.send_error(404); return
        s.send_response(200); s.send_header("Content-Length", str(os.path.getsize(f))); s.end_headers(); shutil.copyfileobj(open(f, "rb"), s.wfile)
    def log_message(s, *a): pass
def feed():
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "/tmp/k.pem", "-out", "/tmp/c.pem", "-days", "30", "-subj", "/CN=github.com", "-addext", "subjectAltName=DNS:github.com", "-addext", "extendedKeyUsage=serverAuth")
    run("sudo", "security", "authorizationdb", "write", "com.apple.trust-settings.admin", "allow")
    r = run("sudo", "security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", "/tmp/c.pem"); say("trust:", r.returncode, r.stderr.strip())
    subprocess.run("echo '127.0.0.1 github.com' | sudo tee -a /etc/hosts >/dev/null; sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder; sudo sysctl -w net.inet.ip.portrange.first=49152 >/dev/null", shell=True)
    h = http.server.ThreadingHTTPServer(("", 8443), Feed); c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain("/tmp/c.pem", "/tmp/k.pem"); h.socket = c.wrap_socket(h.socket, server_side=True)
    threading.Thread(target=h.serve_forever, daemon=True).start()
    r = subprocess.run("echo 'rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port 443 -> 127.0.0.1 port 8443' | sudo pfctl -ef -", shell=True, capture_output=True, text=True); say("443 to here:", r.returncode)
    r = run("curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}", "https://github.com/xcc3641/gocast/releases/latest/download/update-darwin-arm64.json"); say("feed:", r.stdout, r.stderr.strip())
def unfeed(): subprocess.run("sudo pfctl -d; sudo sed -i '' '/127.0.0.1 github.com/d' /etc/hosts; sudo dscacheutil -flushcache", shell=True, capture_output=True)
def clean():
    dmg = glob.glob("new/*.dmg")[0]; r = run("spctl", "-a", "-vv", "-t", "open", "--context", "context:primary-signature", dmg); say(r.stderr.strip()); check("the disk image is notarized", "Notarized Developer ID" in r.stderr)
    r = run("xcrun", "stapler", "validate", dmg); check("and stapled", r.returncode == 0, r.stdout.strip()[-60:])
    install(dmg); r = run("spctl", "-a", "-vv", APP); check("the app is accepted", "accepted" in r.stderr, r.stderr.strip())
    say("open:", run("open", APP).returncode); wait(procs, 20); time.sleep(4); shot("first"); say("   windows:", windows()); works("clean install")
    s = DATA + "/settings.json"; check("it saves its settings", os.path.exists(s))
    check("it quits", stop())
    settings({"spotlightChecked": True, "terminalShortcut": "Ctrl+Alt+T"}); run("open", APP); works("opened again"); check("it quits", stop())
def update(quits):
    install(glob.glob("old/*.dmg")[0]); check("starts from " + OLD, ver() == OLD); settings({"spotlightChecked": True, "terminalShortcut": "Ctrl+Alt+T", "fontSize": 15}); feed()
    try:
        run("open", APP, "--args", "--relaunched"); p = wait(procs, 20); 
        if not check(OLD + " runs", bool(p)): return
        if not quits: run("open", APP); time.sleep(2); say("   0.3.11, opened while it runs:", len(visible()), "windows")
        ready = wait(lambda: glob.glob("/Applications/.mygo-update-*") + glob.glob("/Applications/.Gocast*"), 90); say("   staged:", ready); time.sleep(8); say("   in Applications:", [f for f in os.listdir("/Applications") if "ocast" in f or f.startswith(".mygo")])
        old = p[0][0]
        if quits:
            check(OLD + " quits", stop()); r = wait(lambda: ver() == NEW if os.path.exists(APP) else None, 30); check("replaced as it quit", bool(r)); time.sleep(3)
            if not procs(): run("open", APP)
        else:
            n = wait(lambda: [q for q in procs() if q[0] != old], 240); check("it opened the new version by itself", bool(n), n or (procs(), ver()))
        works("updated"); check("settings kept", json.load(open(DATA + "/settings.json")).get("fontSize") == 15)
        say("   in Applications:", [f for f in os.listdir("/Applications") if "ocast" in f or f.startswith(".mygo")]); check("it quits", stop()); time.sleep(3); run("open", APP); works("updated, opened again"); check("it quits", stop())
    finally: unfeed()
say("macOS", mac, sys.argv[1])
try: {"clean": clean, "update": lambda: update(False), "quit": lambda: update(True)}[sys.argv[1]]()
except Exception as e: shot("error"); check("ran to the end", False, repr(e))
say("FAILED: %s" % fails if fails else "ALL OK"); sys.exit(bool(fails))
