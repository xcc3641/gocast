// The room under the text for Gocast's capsule of two copies kept, which
// floats over the text's end and stays until it is closed (design.md
// 11.14): the last line, and the caret's, are to be seen above it.

import { EditorView } from '@codemirror/view'

const footFor = 150 // as the capsule fades

let foot = 0 // the room, in px from the page's bottom; 0 for no capsule
let inSight = false // the caret's line was, as last looked
let rising = 0

const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches

// aboveFoot keeps the line typed above the capsule.
export const aboveFoot = EditorView.scrollMargins.of(() => (foot ? { bottom: foot } : null))

// under is how far the text must rise for the caret's line to stand clear
// of the room.
function under(v: EditorView): number {
  const c = v.coordsAtPos(v.state.selection.main.head)
  return c ? c.bottom + 5 - (v.scrollDOM.getBoundingClientRect().bottom - foot) : 0
}

// look notes whether the caret's line is in sight, covered or not; read as
// the layout is.
export function look(v: EditorView) {
  const c = v.coordsAtPos(v.state.selection.main.head)
  const box = v.scrollDOM.getBoundingClientRect()
  inSight = !!c && c.bottom > box.top && c.top < box.bottom
}

// clear raises the caret's line from under the capsule, just so far, if it
// was in sight: who reads elsewhere in the text is not moved.
export function clear(v: EditorView, slowly = false) {
  if (!foot || !inSight) return
  v.requestMeasure({
    key: clear,
    read: under,
    write: (by, v) => {
      if (by > 0) rise(v, by, slowly && !reduced())
    },
  })
}

function rise(v: EditorView, by: number, slowly: boolean) {
  const s = v.scrollDOM, start = s.scrollTop, n = ++rising
  if (!slowly) {
    s.scrollTop = start + by
    return
  }
  const doc = v.state.doc, t0 = performance.now()
  let at = start
  const step = (now: number) => {
    // Typed or scrolled meanwhile: that says where the text stands.
    if (n !== rising || v.state.doc !== doc || Math.abs(s.scrollTop - at) > 1) return
    const p = Math.min(Math.max(now - t0, 0) / footFor, 1)
    s.scrollTop = start + by * (1 - Math.pow(1 - p, 3))
    at = s.scrollTop
    if (p < 1) requestAnimationFrame(step)
  }
  requestAnimationFrame(step)
}

// setFoot makes the room px high: at once as it grows, with the caret's
// line rising if it is covered; as it shrinks the text at its very end
// comes down as the capsule fades, by the style sheet's transition.
export function setFoot(v: EditorView, px: number) {
  if (px === foot) return
  const root = document.documentElement.style
  root.setProperty('--foot-for', px < foot ? footFor + 'ms' : '0s')
  if (px) root.setProperty('--foot', px + 'px')
  else root.removeProperty('--foot')
  foot = px
  v.requestMeasure()
  clear(v, true)
}
