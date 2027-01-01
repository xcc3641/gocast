import ApplicationServices
import Cocoa

// What the check sees and does on the screen:
//   ui front                  the app in front
//   ui windows                Gocast's windows that show
//   ui tree                   every element of them: role, texts, frame
//   ui press <label>          clicks the one so labeled; "*text": its label ends so
//   ui scroll <x> <y> <dy>    turns the wheel there
//   ui retina                 sets the display to twice the pixels
//   ui quit                   quits Gocast as its Quit does

let args = CommandLine.arguments
let bundleID = "com.hugo.gocast"

func get(_ e: AXUIElement, _ key: String) -> CFTypeRef? {
  var v: CFTypeRef?
  return AXUIElementCopyAttributeValue(e, key as CFString, &v) == .success ? v : nil
}

func text(_ e: AXUIElement, _ key: String) -> String {
  (get(e, key) as? String) ?? (get(e, key) as? NSNumber)?.stringValue ?? ""
}

func frame(_ e: AXUIElement) -> CGRect {
  var p = CGPoint.zero, s = CGSize.zero
  if let v = get(e, "AXPosition") { AXValueGetValue(v as! AXValue, .cgPoint, &p) }
  if let v = get(e, "AXSize") { AXValueGetValue(v as! AXValue, .cgSize, &s) }
  return CGRect(origin: p, size: s)
}

func texts(_ e: AXUIElement) -> [String] {
  ["AXTitle", "AXDescription", "AXValue", "AXPlaceholderValue"].map { text(e, $0) }.filter { $0 != "" }
}

/// Every element of Gocast's windows; its menus are left out.
func walk(_ visit: (AXUIElement, Int) -> Void) {
  func go(_ e: AXUIElement, _ depth: Int) {
    if depth > 40 || text(e, "AXRole").hasPrefix("AXMenu") { return }
    visit(e, depth)
    for c in (get(e, "AXChildren") as? [AXUIElement]) ?? [] { go(c, depth + 1) }
  }
  for app in NSRunningApplication.runningApplications(withBundleIdentifier: bundleID) {
    go(AXUIElementCreateApplication(app.processIdentifier), 0)
  }
}

func mouse(_ type: CGEventType, _ p: CGPoint) {
  CGEvent(mouseEventSource: nil, mouseType: type, mouseCursorPosition: p, mouseButton: .left)?.post(tap: .cghidEventTap)
  usleep(80_000)
}

switch args[1] {
case "front":
  print(NSWorkspace.shared.frontmostApplication?.localizedName ?? "none")
case "windows":
  let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
  for w in all where (w["kCGWindowOwnerName"] as? String) == "Gocast" {
    let b = w["kCGWindowBounds"] as! [String: Any]
    let width = (b["Width"] as! NSNumber).intValue, height = (b["Height"] as! NSNumber).intValue
    if width > 300, (w["kCGWindowAlpha"] as! NSNumber).doubleValue > 0.5 { print("\(width)x\(height)") }
  }
case "tree":
  walk { e, depth in
    let f = frame(e)
    print(String(repeating: " ", count: depth) + text(e, "AXRole"), texts(e).map { String($0.prefix(200)) },
      "\(Int(f.minX)),\(Int(f.minY)) \(Int(f.width))x\(Int(f.height))")
  }
case "press":
  var hits: [AXUIElement] = []
  walk { e, _ in
    let found = args[2].hasPrefix("*") ? texts(e).contains { $0.hasSuffix(args[2].dropFirst()) } : texts(e).contains(args[2])
    if found { hits.append(e) }
  }
  let buttons = hits.filter { text($0, "AXRole") == "AXButton" }
  if !buttons.isEmpty { hits = buttons }
  guard let e = hits.first else { exit(1) }
  let f = frame(e), middle = CGPoint(x: f.midX, y: f.midY)
  print(hits.count, text(e, "AXRole"), f)
  for type in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] { mouse(type, middle) }
case "scroll":
  mouse(.mouseMoved, CGPoint(x: Double(args[2])!, y: Double(args[3])!))
  for _ in 0..<20 {
    CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1, wheel1: Int32(args[4])!, wheel2: 0, wheel3: 0)?
      .post(tap: .cghidEventTap)
    usleep(10_000)
  }
case "retina":
  let all = [kCGDisplayShowDuplicateLowResolutionModes: true] as CFDictionary
  let modes = (CGDisplayCopyAllDisplayModes(CGMainDisplayID(), all) as! [CGDisplayMode])
    .filter { $0.pixelWidth == 2 * $0.width && $0.width >= 900 }.sorted { $0.width < $1.width }
  if let m = modes.first(where: { $0.width >= 1200 }) ?? modes.last {
    print(m.width, m.height, CGDisplaySetDisplayMode(CGMainDisplayID(), m, nil).rawValue)
  }
case "quit":
  for app in NSRunningApplication.runningApplications(withBundleIdentifier: bundleID) { app.terminate() }
default:
  exit(2)
}
