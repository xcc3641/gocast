// The contents (design.md 11.4a): the page tells Gocast the note's
// headings 1 to 3 and which one's section is in view, and glides to one
// Gocast asks for, flashing it. Gocast draws the dashes and the card.

import type { EditorState } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import type { SyntaxNode } from '@lezer/common'
import { fullTree } from './markdown.ts'

export interface Head {
  level: number // 1 to 3
  text: string // plain: no marks, no link's URL
  from: number // where its line starts
}

// The marks a heading's plain text leaves out.
const marks = new Set(['HeaderMark', 'EmphasisMark', 'CodeMark', 'StrikethroughMark', 'LinkMark', 'URL', 'LinkTitle', 'LinkLabel'])

// plain is the text of node without its marks.
function plain(state: EditorState, node: SyntaxNode): string {
  let out = '', at = node.from
  const skip = (from: number, to: number) => {
    if (from > at) out += state.sliceDoc(at, from)
    at = Math.max(at, to)
  }
  const walk = (n: SyntaxNode) => {
    for (let c = n.firstChild; c; c = c.nextSibling) {
      if (marks.has(c.name)) {
        // A link's URL goes with its parentheses: "](url)".
        skip(c.from, c.to)
      } else walk(c)
    }
  }
  walk(node)
  if (node.to > at) out += state.sliceDoc(at, node.to)
  return out.replace(/\s+/g, ' ').trim()
}

// headings are the note's headings 1 to 3, in order: ATX and setext,
// none in a block of code or a quote's.
export function headings(state: EditorState): Head[] {
  const heads: Head[] = []
  fullTree(state).iterate({
    enter: ref => {
      const m = /^(?:ATX|Setext)Heading([1-6])$/.exec(ref.name)
      if (m) {
        const level = Number(m[1])
        if (level <= 3) {
          const node = ref.node
          const text = plain(state, node)
          heads.push({ level, text, from: state.doc.lineAt(ref.from).from })
        }
        return false
      }
      if (ref.name === 'FencedCode' || ref.name === 'CodeBlock' || ref.name === 'HTMLBlock') return false
      return true
    },
  })
  return heads
}

// topOf is how far below the scroller's top the text of line from is
// (its padding, the room above a heading, left out).
function topOf(view: EditorView, from: number): number {
  const block = view.lineBlockAt(from)
  const scroller = view.scrollDOM.getBoundingClientRect()
  return block.top + view.documentTop - scroller.top + padTop(view, from)
}

function padTop(view: EditorView, from: number): number {
  const dom = view.domAtPos(from).node
  const line = (dom.nodeType === 1 ? (dom as HTMLElement) : dom.parentElement)?.closest('.cm-line')
  return line ? parseFloat(getComputedStyle(line).paddingTop) || 0 : 0
}

// current is the heading whose section is in view (11.4a), -1 for none:
// the last whose top is above a line a quarter down the view; scrolled to
// the end, the last in view.
export function current(view: EditorView, heads: Head[]): number {
  if (!heads.length) return -1
  const s = view.scrollDOM
  const h = s.clientHeight
  const scrolled = s.scrollTop > 0.5
  if (scrolled && s.scrollTop + h >= s.scrollHeight - 1) {
    for (let i = heads.length - 1; i >= 0; i--) {
      const y = topOf(view, heads[i].from)
      if (y >= 0 && y < h) return i
    }
  }
  let cur = -1
  for (let i = 0; i < heads.length; i++) {
    if (topOf(view, heads[i].from) <= h / 4) cur = i
    else break
  }
  return cur
}

// The glide's and the flash's times (11.4a).
const glideFor = 220, flashHold = 300, flashStill = 600

const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches

let gliding = 0

// jump glides the text to heading h, its top 12 below the view's top (or
// as far as the text goes), then flashes it.
export function jump(view: EditorView, h: Head, top = 12) {
  const s = view.scrollDOM
  const target = Math.max(0, Math.min(s.scrollTop + topOf(view, h.from) - top, s.scrollHeight - s.clientHeight))
  const start = s.scrollTop, dist = target - start
  const n = ++gliding
  const land = () => {
    // Heights measured on the way may move it: land on it.
    const again = Math.max(0, Math.min(s.scrollTop + topOf(view, h.from) - top, s.scrollHeight - s.clientHeight))
    s.scrollTop = again
    requestAnimationFrame(() => flash(view, h))
  }
  if (reduced() || Math.abs(dist) < 1) {
    s.scrollTop = target
    requestAnimationFrame(land)
    return
  }
  const t0 = performance.now()
  const step = (now: number) => {
    if (n !== gliding) return
    const p = Math.min((now - t0) / glideFor, 1)
    s.scrollTop = start + dist * (1 - Math.pow(1 - p, 3))
    if (p < 1) requestAnimationFrame(step)
    else land()
  }
  requestAnimationFrame(step)
}

// flash lays the accent at α 0.18 behind the heading's text, 4 wider at
// each side and 2 above and below the letters, held, then faded.
export function flash(view: EditorView, h: Head) {
  const line = view.state.doc.lineAt(h.from)
  const dom = view.domAtPos(line.from).node
  const el = (dom.nodeType === 1 ? (dom as HTMLElement) : dom.parentElement)?.closest('.cm-line') as HTMLElement | null
  if (!el) return
  const range = document.createRange()
  range.selectNodeContents(el)
  const rects = Array.from(range.getClientRects()).filter(r => r.width > 0)
  if (!rects.length) return
  const left = Math.min(...rects.map(r => r.left)), right = Math.max(...rects.map(r => r.right))
  const top = Math.min(...rects.map(r => r.top)), bottom = Math.max(...rects.map(r => r.bottom))
  const host = view.scrollDOM, box = host.getBoundingClientRect()
  const div = document.createElement('div')
  div.className = 'md-flash'
  div.setAttribute('aria-hidden', 'true')
  Object.assign(div.style, {
    left: left - box.left + host.scrollLeft - 4 + 'px',
    top: top - box.top + host.scrollTop - 2 + 'px',
    width: right - left + 8 + 'px',
    height: bottom - top + 4 + 'px',
  })
  host.querySelectorAll('.md-flash').forEach(f => f.remove())
  host.appendChild(div)
  const still = reduced()
  setTimeout(() => {
    if (still) div.remove()
    else {
      div.classList.add('md-fade')
      setTimeout(() => div.remove(), 650)
    }
  }, still ? flashStill : flashHold)
}
