import CoreGraphics
let d = CGMainDisplayID()
let o = [kCGDisplayShowDuplicateLowResolutionModes: true] as CFDictionary
let l = (CGDisplayCopyAllDisplayModes(d, o) as! [CGDisplayMode])
let r = l.filter { $0.pixelWidth == 2 * $0.width && $0.width >= 900 }.sorted { $0.width < $1.width }
print("modes", l.count, "retina", r.map { "\($0.width)x\($0.height)" })
if let m = r.first(where: { $0.width >= 1200 }) ?? r.last { print("set", m.width, m.height, CGDisplaySetDisplayMode(d, m, nil).rawValue) }
