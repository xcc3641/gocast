import CoreGraphics
import Foundation
// Every window of the process named: id, layer, on screen, alpha, frame.
let l = CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as! [[String: Any]]
for w in l where (w["kCGWindowOwnerName"] as? String) == CommandLine.arguments[1] {
  let b = w["kCGWindowBounds"] as! [String: Any]
  print(w["kCGWindowNumber"]!, w["kCGWindowLayer"]!, w["kCGWindowIsOnscreen"] ?? 0, w["kCGWindowAlpha"]!, b["Width"]!, b["Height"]!)
}
