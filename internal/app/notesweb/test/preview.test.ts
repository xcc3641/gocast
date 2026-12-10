// Live preview (design.md 11.13): marks show only where the caret is, and
// nothing changes while an input method composes.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { DecorationSet } from '@codemirror/view'
import type { EditorState } from '@codemirror/state'
import { build, refresh, setComposing, settle, composing } from '../src/preview.ts'
import { at } from './helpers.ts'

// hidden are the ranges the decorations hide (replace), as text.
function hidden(state: EditorState, set: DecorationSet): string[] {
  const out: string[] = []
  set.between(0, state.doc.length, (from, to, deco) => {
    if ((deco.spec as any).widget !== undefined || (to > from && !deco.spec.class && !deco.spec.attributes)) out.push(state.sliceDoc(from, to))
  })
  return out
}

test('a bold word\'s ** show only with the caret in it', () => {
  const away = at('a **bold** word\n|')
  assert.deepEqual(hidden(away, build(away, 0, away.doc.length)), ['**', '**'])
  const inside = at('a **bo|ld** word\n')
  assert.deepEqual(hidden(inside, build(inside, 0, inside.doc.length)), [])
})

test('a heading\'s # shows only on its line', () => {
  const away = at('# Title\n|')
  assert.deepEqual(hidden(away, build(away, 0, away.doc.length)), ['# '])
  const on = at('# Ti|tle\n')
  assert.deepEqual(hidden(on, build(on, 0, on.doc.length)), [])
})

test('a code block\'s fences show only with the caret in it', () => {
  const away = at('```\ncode\n```\n|')
  assert.deepEqual(hidden(away, build(away, 0, away.doc.length)), ['```', '```'])
  const inside = at('```\nco|de\n```\n')
  assert.deepEqual(hidden(inside, build(inside, 0, inside.doc.length)), [])
})

test('a list\'s marks are drawn, raw only with the caret on them', () => {
  const s = at('- [ ] task\n- item\n|')
  assert.deepEqual(hidden(s, build(s, 0, s.doc.length)), ['- [ ] ', '- '])
  const on = at('|- item\n')
  assert.deepEqual(hidden(on, build(on, 0, on.doc.length)), [])
})

test('while an input method composes, the decorations only move', () => {
  let s = at('**bold** |')
  s = s.update({ effects: setComposing.of(true) }).state
  const before = build(s, 0, s.doc.length)
  const tr = s.update({ changes: { from: 0, insert: '中' }, selection: { anchor: 1 } })
  let made = 0
  const next = refresh(before, { startState: s, state: tr.state, changes: tr.changes, docChanged: true, viewportChanged: false, selectionSet: true, transactions: [tr] }, () => {
    made++
    return build(tr.state, 0, tr.state.doc.length)
  })
  assert.equal(made, 0, 'made again while composing')
  // The caret is now in the bold word's line: still hidden, as before.
  assert.deepEqual(hidden(tr.state, next), ['**', '**'])
  // The composition ends: made again once.
  const end = tr.state.update({ effects: setComposing.of(false) })
  refresh(next, { startState: tr.state, state: end.state, changes: end.changes, docChanged: false, viewportChanged: false, selectionSet: false, transactions: [end] }, () => {
    made++
    return build(end.state, 0, end.state.doc.length)
  })
  assert.equal(made, 1)
})

test('a note left as an input method composed in it composes no more as it shows again', () => {
  // notes.show mid-composition keeps the note's state as it was: shown
  // again with no input method composing, its composition ends (its text
  // is told Gocast, its marks made again).
  const kept = at('ce|').update({ effects: setComposing.of(true) }).state
  assert.equal(kept.field(composing), true)
  assert.deepEqual(settle(kept, true), []) // one still composes: its end ends it
  const shown = kept.update({ effects: settle(kept, false) }).state
  assert.equal(shown.field(composing), false)
  assert.deepEqual(settle(at('|'), false), [])
})
