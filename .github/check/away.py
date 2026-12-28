"""Root's, outside the user's session: logs the user out, or restarts the Mac, with an update of Gocast waiting, and writes down what becomes of the app, in the branch release-check-out."""
import base64, glob, json, os, plistlib, subprocess, sys, threading, time, urllib.request
C = json.load(open("/var/away/away.json")); APP = "/Applications/Gocast.app"; L = "/var/away/log"
def sh(c): return subprocess.run(c, shell=True, capture_output=True, text=True).stdout.strip()
MAC = sh("sw_vers -productVersion")
def say(*a):
    s = time.strftime("%H:%M:%S ") + " ".join(map(str, a)); print(s, flush=True); f = open(L, "a"); f.write(s + "\n"); f.flush(); os.fsync(f.fileno())
def tell():
    path = "https://api.github.com/repos/xcc3641/gocast/contents/%s-%s-%s.txt" % (C["run"], C["what"], MAC); h = {"Authorization": "Bearer " + C["token"], "User-Agent": "away"}; sha = None
    try: sha = json.load(urllib.request.urlopen(urllib.request.Request(path + "?ref=release-check-out", headers=h), timeout=15))["sha"]
    except Exception: pass
    b = {"message": "away", "branch": "release-check-out", "content": base64.b64encode(open(L, "rb").read()).decode()}
    if sha: b["sha"] = sha
    try: urllib.request.urlopen(urllib.request.Request(path, data=json.dumps(b).encode(), headers=h, method="PUT"), timeout=15); return True
    except Exception as e: say("not told:", e)
def state():
    try: v = plistlib.load(open(APP + "/Contents/Info.plist", "rb"))["CFBundleShortVersionString"]
    except Exception as e: v = "NO APP"
    p = [l.strip()[:75] for l in sh("ps -axww -o pid=,args=").splitlines() if "/Gocast.app/Contents/MacOS" in l or "mygo-update" in l and "/bin/sh" in l]
    return v, [os.path.basename(x) for x in glob.glob("/Applications/.*ocast*") + glob.glob("/Applications/.mygo*")], p, "console " + sh("stat -f %Su /dev/console"), "awake %d" % sh("pmset -g assertions").count("Gocast: Keep Awake")
def watch(secs):
    end, last = time.time() + secs, None; told = time.time()
    while time.time() < end:
        s = state()
        if s != last:
            say(*s); last = s
            threading.Thread(target=tell, daemon=True).start() # the network goes soon
        if time.time() - told > 5: tell(); told = time.time()
        time.sleep(.1)
    r = sh("codesign --verify --deep --strict %s && echo whole" % APP); say("signature:", r or "BROKEN"); say("saved:", sh("grep -A3 keepAwake '%s/settings.json'" % C["data"])); tell()
first = not os.path.exists("/var/away/gone")
if first:
    open("/var/away/gone", "w").close(); say("macOS", sh("sw_vers -productVersion"), C["what"]); say(*state()); tell()
    # The runner is in the session that ends: quitting properly, it would end the job, and the token with it;
    # killed, this Mac is taken away. Stopped, it stands until launchd kills it, some 20 s later.
    say("runner:", sh("pgrep -fl 'Runner.(Listener|Worker)'")[:300]); sh("pkill -STOP -f 'Runner.(Listener|Worker)'"); tell()
    if C["what"] == "restart": say("restarting, as the Apple menu does"); os.system("sync"); sh("launchctl asuser 501 sudo -u '#501' osascript -e 'tell application \"loginwindow\" to «event aevtrrst»'")
    else: say("logging out, as the Apple menu does"); sh("launchctl asuser 501 sudo -u '#501' osascript -e 'tell application \"loginwindow\" to «event aevtrlgo»'")
    watch(75); say("and hard, had that not done it"); sh("shutdown -r now" if C["what"] == "restart" else "launchctl bootout gui/501"); watch(60)
else: say("--- back after the restart ---"); watch(150)
say("done"); tell()
