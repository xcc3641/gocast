import Carbon
import Cocoa
// As a keyboard: keys type <a-z and space> | tap <code> [cmd|ctrl|opt] | shift (left Shift alone) | source [id] (tells, or chooses, the input source)
let a = CommandLine.arguments
let codes: [Character: CGKeyCode] = ["a":0,"s":1,"d":2,"f":3,"h":4,"g":5,"z":6,"x":7,"c":8,"v":9,"b":11,"q":12,"w":13,"e":14,"r":15,"y":16,"t":17,"o":31,"u":32,"i":34,"p":35,"l":37,"j":38,"k":40,"n":45,"m":46," ":49]
let src = CGEventSource(stateID: .hidSystemState)
func post(_ c: CGKeyCode, _ down: Bool, _ f: CGEventFlags = []) { let e = CGEvent(keyboardEventSource: src, virtualKey: c, keyDown: down)!; e.flags = f; e.post(tap: .cghidEventTap); usleep(40_000) }
func name(_ s: TISInputSource) -> String { Unmanaged<CFString>.fromOpaque(TISGetInputSourceProperty(s, kTISPropertyInputSourceID)).takeUnretainedValue() as String }
switch a[1] {
case "type": for c in a[2] { post(codes[c]!, true); post(codes[c]!, false); usleep(60_000) }
case "tap": // with the modifiers held as a hand does, each told of by its own flagsChanged:
  let m: [String: (CGKeyCode, CGEventFlags, UInt64)] = ["cmd": (55, .maskCommand, 8), "ctrl": (59, .maskControl, 1), "opt": (58, .maskAlternate, 0x20)]
  let held = a.count > 3 ? a[3].split(separator: "+").map { m[String($0)]! } : []
  var f: CGEventFlags = []
  func flag(_ c: CGKeyCode, _ down: Bool) { let e = CGEvent(keyboardEventSource: src, virtualKey: c, keyDown: down)!; e.type = .flagsChanged; e.flags = f; e.post(tap: .cghidEventTap); usleep(40_000) }
  for h in held { f.formUnion(h.1); f.insert(CGEventFlags(rawValue: h.2)); flag(h.0, true) }
  let fn: CGEventFlags = [96, 97, 98, 99, 100, 101, 103, 109, 111, 118, 120, 122].contains(Int(a[2])!) ? .maskSecondaryFn : []
  post(CGKeyCode(a[2])!, true, f.union(fn)); post(CGKeyCode(a[2])!, false, f.union(fn))
  for h in held.reversed() { f.subtract(h.1); f.remove(CGEventFlags(rawValue: h.2)); flag(h.0, false) }
case "shift": // flagsChanged, as the keyboard says it: the left Shift's bit too
  for down in [true, false] { let e = CGEvent(keyboardEventSource: src, virtualKey: 56, keyDown: down)!; e.type = .flagsChanged; e.flags = down ? [.maskShift, CGEventFlags(rawValue: 2)] : []; e.post(tap: .cghidEventTap); usleep(60_000) }
case "source":
  if a.count > 2, let l = TISCreateInputSourceList(nil, true)?.takeRetainedValue() as? [TISInputSource] { for s in l where name(s) == a[2] { print(name(s), "enable", TISEnableInputSource(s), "select", TISSelectInputSource(s)) } }
  print("now", name(TISCopyCurrentKeyboardInputSource().takeRetainedValue()))
default: exit(2)
}
