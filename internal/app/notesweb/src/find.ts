// Find (design.md 11.4): Gocast's own bar says what to look for; the page
// finds it in the note, ignoring case, and shows where: every match
// marked, the current one brighter.

import { StateEffect, StateField, type Extension } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView } from '@codemirror/view'

export interface Found {
  ranges: [number, number][] // every match, in order
  current: number // the current one's index, -1 for none
}

export const setFound = StateEffect.define<Found>()

// findIn is where query is in text, ignoring case, the matches apart, as
// the editor's positions (text is the editor's, its line breaks one).
export function findIn(text: string, query: string): [number, number][] {
  if (!query) return []
  const esc = query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const re = new RegExp(esc, 'giu')
  const out: [number, number][] = []
  for (const m of text.matchAll(re)) out.push([m.index!, m.index! + m[0].length])
  return out
}

const all = Decoration.mark({ class: 'md-find' })
const current = Decoration.mark({ class: 'md-find-current' })

// decorate is the decorations of found, in a text length long.
export function decorate(found: Found, length: number): DecorationSet {
  const out = []
  for (let i = 0; i < found.ranges.length; i++) {
    const [from, to] = found.ranges[i]
    if (from < 0 || to > length || to <= from) continue
    out.push((i === found.current ? current : all).range(from, to))
  }
  return Decoration.set(out, true)
}

// found holds the matches shown; an edit moves them until Go says anew.
export const found = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(set, tr) {
    set = set.map(tr.changes)
    for (const e of tr.effects) if (e.is(setFound)) set = decorate(e.value, tr.state.doc.length)
    return set
  },
  provide: f => EditorView.decorations.from(f),
})

export function findMatches(): Extension {
  return found
}
