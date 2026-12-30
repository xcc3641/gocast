// A note's text put in place of another as it was changed elsewhere (on
// another device, by the command line): only the lines that differ change,
// so that the caret, the scroll and the undo of what was typed here stay
// with the text they were at (design.md 11.14).

import { EditorSelection, Transaction, type ChangeSpec, type EditorState, type Text, type TransactionSpec } from '@codemirror/state'
import { lineBreak } from './markdown.ts'

// The most lines compared one by one, old times new: more, and they are
// one change.
const mostPairs = 4_000_000

// same pairs the lines of a and b that are the same, in order: for each
// line of a, its line in b, or -1.
function same(a: string[], b: string[]): Int32Array {
  const to = new Int32Array(a.length).fill(-1)
  let from = 0, aEnd = a.length, bEnd = b.length
  while (from < aEnd && from < bEnd && a[from] === b[from]) to[from] = from++
  while (aEnd > from && bEnd > from && a[aEnd - 1] === b[bEnd - 1]) to[--aEnd] = --bEnd
  const n = aEnd - from, m = bEnd - from
  if (n === 0 || m === 0 || n * m > mostPairs) return to
  // The longest run of lines they share, by dynamic programming.
  const w = m + 1
  const best = new Uint32Array((n + 1) * w)
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      best[i * w + j] = a[from + i] === b[from + j] ? best[(i + 1) * w + j + 1] + 1 : Math.max(best[(i + 1) * w + j], best[i * w + j + 1])
    }
  }
  for (let i = 0, j = 0; i < n && j < m; ) {
    if (a[from + i] === b[from + j]) to[from + i++] = from + j++
    else if (best[(i + 1) * w + j] >= best[i * w + j + 1]) i++
    else j++
  }
  return to
}

// where is the place in the text after (its lines) of pos in doc: in the
// same line at the same place, in the line changed in its stead, or at the
// start of the nearest line after it that is still there.
function place(doc: Text, to: Int32Array, after: Text, pos: number): number {
  const line = doc.lineAt(pos)
  const i = line.number - 1, col = pos - line.from
  if (to[i] >= 0) return after.line(to[i] + 1).from + col
  // The gap of lines changed around it, in both texts.
  let lo = i, hi = i
  while (lo > 0 && to[lo - 1] < 0) lo--
  while (hi < to.length && to[hi] < 0) hi++
  const newLo = lo > 0 ? to[lo - 1] + 1 : 0
  const newHi = hi < to.length ? to[hi] : after.lines
  if (hi - lo === newHi - newLo) {
    // As many lines: its own, changed.
    const now = after.line(newLo + (i - lo) + 1)
    let head = 0
    while (head < line.length && head < now.length && line.text[head] === now.text[head]) head++
    let tail = 0
    while (tail < line.length - head && tail < now.length - head && line.text[line.length - 1 - tail] === now.text[now.length - 1 - tail]) tail++
    if (col <= head) return now.from + col
    if (col >= line.length - tail) return now.to - (line.length - col)
    return now.from + Math.min(col, now.length)
  }
  return newHi < after.lines ? after.line(newHi + 1).from : after.length
}

// replaceText is the change of a state that makes its text text, null when
// it cannot keep the state: the line breaks are of another kind.
export function replaceText(state: EditorState, text: string): TransactionSpec | null {
  if (lineBreak(text) !== state.lineBreak) return null
  const doc = state.doc
  const after = state.toText(text)
  const to = same(doc.toJSON(), after.toJSON())
  const changes: ChangeSpec[] = []
  // Each gap between lines that stay is a change.
  for (let i = 0, j = 0; i < to.length || j < after.lines; ) {
    if (i < to.length && to[i] === j) {
      i++
      j++
      continue
    }
    let hi = i
    while (hi < to.length && to[hi] < 0) hi++
    const newHi = hi < to.length ? to[hi] : after.lines
    // Whole lines, each with the break after it; at the end of the text,
    // the break before.
    const last = hi === to.length
    let from = i < to.length ? doc.line(i + 1).from : doc.length
    let end = last ? doc.length : doc.line(hi + 1).from
    let insFrom = j < after.lines ? after.line(j + 1).from : after.length
    const insEnd = newHi < after.lines ? after.line(newHi + 1).from : after.length
    if (last && i > 0 && (i === to.length || j === after.lines)) {
      from = doc.line(i).to
      insFrom = after.line(j).to
    }
    changes.push({ from, to: end, insert: after.slice(insFrom, insEnd) })
    i = hi
    j = newHi
  }
  const sel = state.selection.main
  return {
    changes,
    selection: EditorSelection.single(place(doc, to, after, sel.anchor), place(doc, to, after, sel.head)),
    annotations: Transaction.addToHistory.of(false),
  }
}

// placeIn is where the caret goes in the text after, of a state that
// cannot be kept.
export function placeIn(state: EditorState, after: EditorState): number {
  return place(state.doc, same(state.doc.toJSON(), after.doc.toJSON()), after.doc, state.selection.main.head)
}

