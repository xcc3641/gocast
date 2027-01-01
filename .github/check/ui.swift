import ApplicationServices
import Cocoa
// What the check looks at and clicks: ui front | quit | watch <file> | tree <process> | press <process> <label> [nth] | click <x> <y>
let a = CommandLine.arguments
setvbuf(stdout, nil, _IOLBF, 0)
func get(_ e: AXUIElement, _ k: String) -> CFTypeRef? { var v: CFTypeRef?; return AXUIElementCopyAttributeValue(e, k as CFString, &v) == .success ? v : nil }
func str(_ e: AXUIElement, _ k: String) -> String { (get(e, k) as? String) ?? (get(e, k) as? NSNumber)?.stringValue ?? "" }
func frame(_ e: AXUIElement) -> CGRect {
  var p = CGPoint.zero, s = CGSize.zero
  if let v = get(e, "AXPosition") { AXValueGetValue(v as! AXValue, .cgPoint, &p) }
  if let v = get(e, "AXSize") { AXValueGetValue(v as! AXValue, .cgSize, &s) }
  return CGRect(origin: p, size: s)
}
func pids(_ name: String) -> [pid_t] {
  let o = Pipe(), p = Process(); p.executableURL = URL(fileURLWithPath: "/bin/ps"); p.arguments = ["-axww", "-o", "pid=,args="]; p.standardOutput = o; try! p.run()
  let d = o.fileHandleForReading.readDataToEndOfFile()
  return String(decoding: d, as: UTF8.self).split(separator: "\n").compactMap { l in
    let f = l.split(separator: " ", maxSplits: 1); guard f.count == 2, f[1].contains("/MacOS/" + name), !f[1].contains("--terminal-host"), !f[1].contains("ui ") else { return nil }
    return pid_t(f[0])
  }
}
func walk(_ e: AXUIElement, _ d: Int, _ f: (AXUIElement, Int) -> Void) { if d > 40 { return }; f(e, d); for c in (get(e, "AXChildren") as? [AXUIElement]) ?? [] { walk(c, d + 1, f) } }
func words(_ e: AXUIElement) -> [String] { ["AXTitle", "AXDescription", "AXValue", "AXPlaceholderValue", "AXIdentifier"].map { str(e, $0) } }
func click(_ p: CGPoint) {
  for t in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] { CGEvent(mouseEventSource: nil, mouseType: t, mouseCursorPosition: p, mouseButton: .left)?.post(tap: .cghidEventTap); usleep(80_000) }
}
switch a[1] {
case "front": print(NSWorkspace.shared.frontmostApplication?.localizedName ?? "none")
case "top": // whose ordinary window is in front of all
  let l = (CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]]) ?? []
  print(l.first { ($0["kCGWindowLayer"] as? NSNumber)?.intValue == 0 && (($0["kCGWindowAlpha"] as? NSNumber)?.doubleValue ?? 0) > 0 }?["kCGWindowOwnerName"] ?? "none")
case "quit": for r in NSRunningApplication.runningApplications(withBundleIdentifier: "com.hugo.gocast") { print(r.processIdentifier, r.terminate()) }
case "watch":
  while true {
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.03))
    let l = (CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]]) ?? []
    let w = l.filter { ($0["kCGWindowOwnerName"] as? String) == "Gocast" }.compactMap { w -> String? in
      let b = w["kCGWindowBounds"] as! [String: Any], h = (b["Height"] as! NSNumber).intValue, al = (w["kCGWindowAlpha"] as! NSNumber).doubleValue
      return h > 40 && al > 0 ? "\(b["Width"]!)x\(h)@\(w["kCGWindowLayer"]!)/\(al)" : nil }
    print(Date().timeIntervalSince1970, (NSWorkspace.shared.frontmostApplication?.localizedName ?? "none").replacingOccurrences(of: " ", with: "_"), w.joined(separator: ","))
  }
case "tree":
  print("trusted", AXIsProcessTrusted())
  for p in pids(a[2]) { print("pid", p); walk(AXUIElementCreateApplication(p), 0) { e, d in
    let r = str(e, "AXRole"), f = frame(e); if r == "AXMenuItem" || r == "AXMenuBarItem" || r == "AXMenu" { return }
    print(String(repeating: " ", count: d) + r, words(e).filter { $0 != "" }.map { String($0.prefix(160)) }, "\(Int(f.minX)),\(Int(f.minY)) \(Int(f.width))x\(Int(f.height))", (get(e, "AXEnabled") as? Bool) == false ? "disabled" : "") } }
case "focus":
  for p in pids(a[2]) { let e = AXUIElementCreateApplication(p)
    let w = get(e, "AXFocusedWindow").map { str($0 as! AXUIElement, "AXTitle") } ?? "none", f = get(e, "AXFocusedUIElement").map { str($0 as! AXUIElement, "AXRole") + " " + String(str($0 as! AXUIElement, "AXDescription").prefix(60)) } ?? "none"
    print("window:", w, "| focus:", f, "| front:", NSWorkspace.shared.frontmostApplication?.localizedName ?? "none") }
case "press", "at":
  var hits: [AXUIElement] = []
  for p in pids(a[2]) { walk(AXUIElementCreateApplication(p), 0) { e, _ in if !str(e, "AXRole").hasPrefix("AXMenu"), words(e).contains(a[3]) { hits.append(e) } } }
  let b = hits.filter { str($0, "AXRole") == "AXButton" }; if !b.isEmpty { hits = b }
  // The leftmost (first), the rightmost (last), or the nth.
  let by = a.count > 4 ? a[4] : "0"; if by == "first" || by == "last" { hits.sort { (frame($0).minX < frame($1).minX) == (by == "first") } }
  let n = Int(by) ?? 0
  guard hits.count > n else { print("none of", hits.count); exit(1) }
  let f = frame(hits[n]); print(hits.count, str(hits[n], "AXRole"), f)
  if a[1] == "press" { click(CGPoint(x: f.midX, y: f.midY)) }
case "move": // as a hand does: the last of the way in steps
  for i in stride(from: 12.0, through: 0, by: -1) { CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: CGPoint(x: Double(a[2])! + 3 * i, y: Double(a[3])! + 2 * i), mouseButton: .left)?.post(tap: .cghidEventTap); usleep(15_000) }
case "click": click(CGPoint(x: Double(a[2])!, y: Double(a[3])!))
case "scroll":
  CGEvent(mouseEventSource: nil, mouseType: .mouseMoved, mouseCursorPosition: CGPoint(x: Double(a[2])!, y: Double(a[3])!), mouseButton: .left)?.post(tap: .cghidEventTap); usleep(100_000)
  for _ in 0..<20 { CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1, wheel1: Int32(a[4])!, wheel2: 0, wheel3: 0)?.post(tap: .cghidEventTap); usleep(15_000) }
default: exit(2)
}
