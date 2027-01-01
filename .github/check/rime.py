"""Chinese in the floating terminal with Squirrel: left Shift, and the first word after the focus is back."""
import glob, os, shutil, sys, time
sys.path.insert(0, os.path.dirname(__file__))
from check import say, check, run, procs, wait, shot, stop, install, settings, crashes, visible, fails, DATA, mac
GOT, RIME = "/tmp/got", os.path.expanduser("~/Library/Rime"); SQ = "/Library/Input Methods/Squirrel.app/Contents/MacOS/Squirrel"
def keys(*a): r = run("./keys", *a); r.stderr and say("   keys:", r.stderr.strip()); return r.stdout.strip()
def ui(*a): return run("./ui", *a).stdout.strip()
def got():
    time.sleep(1.2); s = open(GOT, "rb").read().decode("utf-8", "replace") if os.path.exists(GOT) else ""; open(GOT, "w").close(); return s
def typed(label, want, word="nihao "): keys("type", word); g = got(); return check(label, want(g), repr(g))
zh = lambda s: "你好" in s and "nihao" not in s
en = lambda s: s.strip() == "nihao"
def conf(ascii):
    os.makedirs(RIME, exist_ok=True)
    open(RIME + "/squirrel.custom.yaml", "w").write("patch:\n  app_options/com.hugo.gocast:\n    ascii_mode: %s\n  style/inline_preedit: true\n" % str(ascii).lower())
    open(RIME + "/default.custom.yaml", "w").write("patch:\n  ascii_composer/switch_key/Shift_L: commit_code\n  ascii_composer/switch_key/Shift_R: noop\n  schema_list:\n    - schema: luna_pinyin_simp\n")
    r = run(SQ, "--build", cwd=RIME); run("killall", "Squirrel"); time.sleep(2); say("   Squirrel built", r.returncode, r.stderr[-300:])
    keys("source", "com.apple.keylayout.ABC"); time.sleep(1); say("  ", keys("source", "im.rime.inputmethod.Squirrel")); time.sleep(3)
def textedit():
    open("/tmp/a.txt", "w").write(""); run("open", "-a", "TextEdit", "/tmp/a.txt"); time.sleep(4); run("osascript", "-e", 'tell application "TextEdit" to activate'); time.sleep(1)
    t = lambda: run("osascript", "-e", 'tell application "TextEdit" to get text of document 1').stdout.strip()
    keys("type", "nihao "); time.sleep(1); one = t(); keys("shift"); keys("type", "nihao "); time.sleep(1); two = t(); shot("textedit")
    check("TextEdit: Chinese, then English after Shift", "你好" in one and two.endswith("nihao"), (one, two)); run("killall", "TextEdit")
def term(): keys("tap", "122"); time.sleep(2.5)
def gocast(name, where, ascii):
    install(where); run("sudo", "xattr", "-cr", "/Applications/Gocast.app")
    settings({"terminalShortcut": "F1"}); conf(ascii)
    run("open", "/Applications/Gocast.app"); wait(procs, 20); time.sleep(6)
    label = "%s, %s by default" % (name, "English" if ascii else "Chinese"); say("==", label, [w[3:] for w in visible()])
    keys("tap", "53"); keys("tap", "53"); run("osascript", "-e", 'tell application "Finder" to activate'); time.sleep(1)
    term(); got(); say("   source", keys("source"), ui("focus", "Gocast")); shot(name + str(ascii) + "-open")
    if ascii:
        typed(label + ": English at first", en); keys("shift"); typed(label + ": Chinese after Shift", zh); shot(name + "-after-shift")
        typed(label + ": and on", zh); keys("shift"); typed(label + ": English after Shift again", en); keys("shift"); typed(label + ": Chinese again", zh)
        term(); time.sleep(1); term(); g = (keys("type", "nihao "), got())[1]; say("   hidden and shown:", repr(g)); keys("shift"); g = (keys("type", "nihao "), got())[1]; say("   Shift after it:", repr(g))
    else:
        typed(label + ": Chinese at once", zh); typed(label + ": and on", zh)
        for i in range(3): term(); term(); typed(label + ": the first word, hidden and shown %d" % i, zh)
        for i in range(3):
            keys("tap", "17", "cmd"); time.sleep(3); got(); typed(label + ": the first word of a new tab %d" % i, zh)
            keys("tap", "13", "cmd"); time.sleep(1.5); typed(label + ": the first word as the tab closes %d" % i, zh)
        keys("shift"); typed(label + ": English after Shift", en)
    shot(name + str(ascii) + "-end"); crashes(label); stop()
for f in (".zshrc", ".bash_profile", ".bashrc"):
    open(os.path.expanduser("~/" + f), "a").write('\ncase $- in *i*) exec /usr/bin/python3 /tmp/tap.py;; esac\n')
open("/tmp/tap.py", "w").write("import os,tty\ntty.setraw(0)\nprint('ready',end='\\r\\n',flush=True)\nwhile True:\n b=os.read(0,999)\n if not b: break\n open('/tmp/got','ab').write(b); os.write(1,b)\n")
say("macOS", mac, "pkg", run("sudo", "installer", "-pkg", "Squirrel.pkg", "-target", "/").returncode)
for o in ("--register-input-source", "--enable-input-source", "--select-input-source"): r = run(SQ, o); say("  ", o, r.returncode, r.stdout[-200:], r.stderr[-200:])
conf(True); say("   source", keys("source")); shot("start"); textedit()
for name, d in (("0.5.0", "new"), ("0.5.1", "next"), ("beta20", "b20")):
    for dmg in glob.glob(d + "/*.dmg")[:1]:
        for ascii in (True, False):
            try: gocast(name, dmg, ascii)
            except Exception as e: check("%s %s ran" % (name, ascii), False, repr(e))
say("FAILED" if fails else "ALL OK", fails); sys.exit(bool(fails))
