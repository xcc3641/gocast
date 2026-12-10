// Find (design.md 11.4): Gocast's own bar looks for the text; the page
// only shows where: every match on yellow, the current one brighter. The
// ranges are the editor's positions, from Go.

import { StateEffect, StateField, type Extension } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView } from '@codemirror/view'

export interface Found {
  ranges: [number, number][] // every match, in order
  current: number // the current one's index, -1 for none
}

export const setFound = StateEffect.define<Found>()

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
