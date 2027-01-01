"""Chinese in the floating terminal with Squirrel: left Shift, and the first word after the focus is back."""
import glob, os, shutil, sys, time
sys.path.insert(0, os.path.dirname(__file__))
from check import hosts, windows, say, check, run, procs, wait, shot, stop, install, settings, crashes, visible, fails, DATA, BASE, mac
GOT, RIME = "/tmp/got", os.path.expanduser("~/Library/Rime"); SQ = "/Library/Input Methods/Squirrel.app/Contents/MacOS/Squirrel"
def keys(*a): r = run("./keys", *a); r.stderr and say("   keys:", r.stderr.strip()); return r.stdout.strip()
def ui(*a): return run("./ui", *a).stdout.strip()
def got():
    time.sleep(1.2); s = open(GOT, "rb").read().decode("utf-8", "replace") if os.path.exists(GOT) else ""; open(GOT, "w").close(); return s
def typed(label, want, word="nihao "): keys("type", word); g = got(); return check(label, want(g), repr(g))
zh = lambda s: "你好" in s and "nihao" not in s
en = lambda s: s.strip() == "nihao"
SQ_ON = """<dict><key>Bundle ID</key><string>im.rime.inputmethod.Squirrel</string><key>Input Mode</key><string>im.rime.inputmethod.Squirrel.Hans</string><key>InputSourceKind</key><string>Input Mode</string></dict>""", """<dict><key>Bundle ID</key><string>im.rime.inputmethod.Squirrel</string><key>InputSourceKind</key><string>Keyboard Input Method</string></dict>"""
ABC, RIMEID, PINYIN = "com.apple.keylayout.ABC", "im.rime.inputmethod.Squirrel.Hans", "com.apple.inputmethod.SCIM.ITABC"
def enable():
    for d in ("<dict><key>Bundle ID</key><string>com.apple.inputmethod.SCIM</string><key>InputSourceKind</key><string>Keyboard Input Method</string></dict>", "<dict><key>Bundle ID</key><string>com.apple.inputmethod.SCIM</string><key>Input Mode</key><string>com.apple.inputmethod.SCIM.ITABC</string><key>InputSourceKind</key><string>Input Mode</string></dict>"): run("defaults", "write", "com.apple.HIToolbox", "AppleEnabledInputSources", "-array-add", d)
    for d in SQ_ON: run("defaults", "write", "com.apple.inputsources", "AppleEnabledThirdPartyInputSources", "-array-add", d)
    run("defaults", "write", "com.apple.HIToolbox", "AppleGlobalTextInputProperties", "-dict", "TextInputGlobalPropertyPerContextInput", "-int", "1") # as on the user's Mac
    run("defaults", "write", "com.apple.symbolichotkeys", "AppleSymbolicHotKeys", "-dict-add", "60", "<dict><key>enabled</key><true/><key>value</key><dict><key>parameters</key><array><integer>32</integer><integer>49</integer><integer>262144</integer></array><key>type</key><string>standard</string></dict></dict>")
    run("/System/Library/PrivateFrameworks/SystemAdministration.framework/Resources/activateSettings", "-u"); run("killall", "cfprefsd"); run("killall", "TextInputMenuAgent"); run("killall", "ControlCenter"); time.sleep(5)
    for s in (ABC, PINYIN, RIMEID): say("  ", s, "->", source(s))
def source(s=None):
    r = keys("source", s) if s else keys("source"); time.sleep(1.2 if s else 0); return r.splitlines()[-1].replace("now ", "") if r else "none"
def chosen(s): # until it is so
    for _ in range(10):
        if source() == s: return True
        source(s)
    say("   NOT chosen:", s, "but", source()); return False
def conf(ascii):
    os.makedirs(RIME, exist_ok=True)
    open(RIME + "/squirrel.custom.yaml", "w").write("patch:\n  app_options/com.hugo.gocast:\n    ascii_mode: %s\n  style/inline_preedit: true\n" % str(ascii).lower())
    open(RIME + "/default.custom.yaml", "w").write("patch:\n  ascii_composer/good_old_caps_lock: true\n  ascii_composer/switch_key/Shift_L: commit_code\n  ascii_composer/switch_key/Shift_R: noop\n  schema_list:\n    - schema: luna_pinyin_simp\n")
    import re # Squirrel's own "Deploy" reads squirrel.custom.yaml; --build leaves it out
    chosen(ABC); r = run(SQ, "--build", cwd=RIME); run("rm", "-f", RIME + "/build/squirrel.yaml"); run("killall", "Squirrel"); time.sleep(2); chosen(RIMEID); time.sleep(2); run(SQ, "--reload")
    def is_(): 
        try: m = re.search(r"com\.hugo\.gocast\W*ascii_mode: (\w+)", open(RIME + "/build/squirrel.yaml").read()); return m and m[1] == str(ascii).lower()
        except OSError: return False
    check("Squirrel has ascii_mode %s for Gocast" % ascii, bool(wait(is_, 30))); time.sleep(4); chosen(RIMEID)
def edit():
    run("open", "-a", "TextEdit", "/tmp/a.txt"); wait(lambda: ui("front") == "TextEdit", 15); time.sleep(1.5)
def text(): # all TextEdit holds, then none of it
    time.sleep(1); import re; m = re.search(r"AXTextArea \[(.*?)\]", ui("tree", "TextEdit")); keys("tap", "0", "cmd"); keys("tap", "51"); return m[1] if m else ""
def control():
    open("/tmp/a.txt", "w").write(""); edit(); chosen(RIMEID); keys("type", "nihao "); one = text(); shot("textedit"); keys("shift"); keys("type", "nihao "); two = text(); keys("shift"); keys("type", "nihao "); three = text()
    check("TextEdit: Chinese; English after Shift; Chinese after it again", "你好" in one and "nihao" in two.lower() and "你好" in three, (one, two, three))
def start(where, s):
    install(where); run("sudo", "xattr", "-cr", "/Applications/Gocast.app"); settings(dict(BASE, terminalShortcut=["Ctrl+Alt+T", "F1"][F1])); edit(); chosen(s)
    run("open", "/Applications/Gocast.app", "--args", "--relaunched"); wait(procs, 20); time.sleep(6); edit()
F1 = 0
def term(): keys("tap", "122") if F1 else keys("tap", "17", "ctrl+opt"); time.sleep(2)
def opened(): # or there is nothing to check
    term(); time.sleep(2); assert visible(), "no terminal: %s %s" % (windows(), ui("focus", "Gocast"))
def there(label): # the terminal has the keyboard
    f = ui("focus", "Gocast"); say("   %s: source %s, %s" % (label, source(), f)); return f
def word(w="nihao "): keys("type", w); return got()
def A(name, where): # the user's: English by default in Gocast
    start(where, RIMEID); conf(True); edit(); chosen(RIMEID); opened(); got(); there("opened"); shot(name + "-A")
    l = name + ", English by default: "; typed(l + "English at first", en); keys("shift"); typed(l + "Chinese after Shift", zh); shot(name + "-A-shift"); typed(l + "and on", zh); keys("shift"); typed(l + "English after Shift", en)
    for i in range(3): # from another app, hidden and shown, Shift each time
        term(); edit(); g = text(); keys("type", "nihao "); say("   TextEdit meanwhile:", repr(text())); term(); there("back"); a = word(); keys("shift"); b = word(); check(l + "Shift turns it, back from TextEdit, %d" % i, en(a) != en(b) and zh(a) != zh(b), (a, b))
        if zh(b): keys("shift")
    for how in ("ctrl", "cmd"): # Shift right after a chord
        term(); term(); keys("tap", "8", how); got(); a = word(); keys("shift"); b = word(); check(l + "Shift after a key with " + how, en(a) != en(b), (a, b))
def B(name, where, s, sname): # the first word, in Chinese
    if not chosen(s): raise Exception(sname + " cannot be chosen")
    start(where, s); conf(False) if s == RIMEID else None; edit(); chosen(s); opened(); chosen(s); got(); there("opened"); l = "%s, %s: " % (name, sname); typed(l + "Chinese", zh); typed(l + "and on", zh); shot(name + "-B-" + sname)
    for i in range(3): term(); edit(); term(); typed(l + "the first word, back from another app %d" % i, zh)
    for i in range(3):
        keys("tap", "17", "cmd"); time.sleep(2.5); got(); typed(l + "of a new tab %d" % i, zh); keys("tap", "18", "cmd"); time.sleep(1.5); typed(l + "back by Cmd-1 %d" % i, zh); keys("tap", "19", "cmd"); time.sleep(1); typed(l + "by Cmd-2 %d" % i, zh); keys("tap", "13", "cmd"); time.sleep(1.5); typed(l + "as the tab closes %d" % i, zh)
    for i in range(3): # the new tab menu, by Return, and back
        say("  ", ui("press", "Gocast", "New tab (⌘T)")); time.sleep(1.5); i or shot(name + "-menu"); keys("tap", "125"); keys("tap", "36"); time.sleep(3); got(); typed(l + "of a tab from the menu %d" % i, zh)
        keys("tap", "18", "cmd"); time.sleep(1.5); typed(l + "back from it, the first word %d" % i, zh); typed(l + "and the second %d" % i, zh); keys("tap", "19", "cmd"); time.sleep(1); keys("tap", "13", "cmd"); time.sleep(1.5)
    keys("tap", "9", "cmd"); got() # paste
    if "New tab" not in ui("tree", "Gocast"): print(ui("tree", "Gocast")[:3000])
def C(name, where): # the source kept for the terminal: ABC as Gocast starts
    start(where, ABC); conf(False); edit(); chosen(ABC); opened(); there("opened with ABC"); got(); say("   typed:", repr(word())); keys("tap", "49", "ctrl"); time.sleep(1); there("after Ctrl-Space"); a = word()
    check(name + ": Chinese once the input source is switched in the terminal", zh(a) or source() != RIMEID, a)
    chosen(RIMEID); there("Squirrel chosen"); typed(name + ": Chinese once Squirrel is chosen", zh); term(); edit(); chosen(ABC); term(); s = source(); there("back, ABC in TextEdit"); g = word(); say("   typed:", repr(g)); check(name + ": what it types is its source's", zh(g) == (s == RIMEID), (s, g))
    term(); edit(); chosen(RIMEID); term(); s = source(); g = word(); check(name + ": back, Squirrel in TextEdit: as its source", zh(g) == (s == RIMEID), (s, g)); say("   the source then:", s)
LINKS = r'''import os,tty,time
c,l=os.get_terminal_size(); tty.setraw(0); o=lambda x: os.write(1,x.encode())
b="\x1b[%d;1H"%(l//2+1)+"".join("\x1b[48;2;28;%d;%dmx"%(232+((218+i)>>8),(218+i)&255) for i in range(103))+"\x1b[0m\x1b[1;1H\x1b[1;38;2;28;233;65m\x1b]8;id=a;https://example.com/\x1b\\\x1b[%d;1H\x1b]8;;\x1b\\"%l
for r in range(0,1200,4): o("\x1b[0m\x1b[2J\x1b[3J\x1b[%d;1H"%l+"\n"*r+b); time.sleep(.005)
for i in range(4000): o("\x1b[38;2;%d;%d;%dm\x1b]8;id=%d;https://example.com/%d\x1b\\link %d \x1b]8;;\x1b\\"%(i%256,i*7%256,i*13%256,i%50,i,i)+("\r\n" if i%5==0 else ""))
o("\x1b[0m\r\nalive\r\n"); open("/tmp/alive","w").write("%dx%d"%(c,l))
while True:
 b=os.read(0,999)
 if not b: break
 open("/tmp/got","ab").write(b); os.write(1,b)
'''
def L(name, where): # many colors and links: the crash of before MyGo beta.20
    tap = open("/tmp/tap.py").read(); open("/tmp/tap.py", "w").write(LINKS); run("rm", "-f", "/tmp/alive"); start(where, ABC); chosen(ABC); opened(); h = hosts(); say("   hosts", h); wait(lambda: os.path.exists("/tmp/alive"), 40); time.sleep(2)
    a = os.path.exists("/tmp/alive") and open("/tmp/alive").read(); check(name + ": its programs live through many colors with links", bool(a) and hosts() == h, (a, hosts())); got(); typed(name + ": and take what is typed", en); shot(name + "-L"); open("/tmp/tap.py", "w").write(tap)
for f in (".zshrc", ".bash_profile", ".bashrc"):
    open(os.path.expanduser("~/" + f), "a").write('\ncase $- in *i*) exec /usr/bin/python3 /tmp/tap.py;; esac\n')
open("/tmp/tap.py", "w").write("import os,tty\ntty.setraw(0)\nprint('ready',end='\\r\\n',flush=True)\nwhile True:\n b=os.read(0,999)\n if not b: break\n open('/tmp/got','ab').write(b); os.write(1,b)\n")
say("macOS", mac, "pkg", run("sudo", "installer", "-pkg", "Squirrel.pkg", "-target", "/").returncode); run("killall", "System Settings")
enable(); conf(True); control()
V = [("0.5.0", "new/*.dmg"), ("0.5.2", "b20/*.dmg")]
for name, d in V:
    for fn, a in {"A": [(A, ())], "B": [(B, (RIMEID, "Squirrel"))], "P": [(B, (PINYIN, "Pinyin"))], "C": [(C, ())], "L": [(L, ())]}[sys.argv[1]]:
        try: fn(name, glob.glob(d)[0], *a)
        except Exception as e: import traceback; traceback.print_exc(); check("%s %s ran" % (name, fn.__name__), False, repr(e))
        shot("%s-%s-end" % (name, fn.__name__)); crashes(name); stop()
say("FAILED" if fails else "ALL OK", fails); sys.exit(bool(fails))
