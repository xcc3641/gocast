// The keys the page leaves (design.md 11.9, 11.13): WebKit hands the
// window the keys no handler took, so the editor's keymap must not take
// the window's own.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { keymap } from '@codemirror/view'
import { noteEditorState, formatKeys } from '../src/editor.ts'

// The window's keys (notes.go shortcuts, notecards.go), as CodeMirror
// names them; Mod is ⌘ on the Mac.
const windowKeys = [
  'Mod-n', 'Mod-p', 'Shift-Mod-p', 'Mod-k', 'Mod-f', 'Mod-g', 'Shift-Mod-g', 'Shift-Mod-c', 'Ctrl-x',
  'Mod-=', 'Mod--', 'Mod-0', 'Mod-w', 'Mod-q', 'Escape',
  ...Array.from({ length: 9 }, (_, i) => `Mod-${i + 1}`),
]

// norm writes a key as one form: the modifiers sorted.
function norm(key: string): string {
  const parts = key.split('-')
  let last = parts.pop()!
  if (last === '' ) last = '-' // "Mod--"
  const mods = parts.filter(Boolean).map(m => (m === 'Cmd' || m === 'Meta' ? 'Mod' : m)).sort()
  return [...mods, last.toLowerCase()].join('-')
}

test('the keymap leaves the window its keys', () => {
  const state = noteEditorState('text', formatKeys(() => {}))
  const bound = new Set<string>()
  for (const bindings of state.facet(keymap)) {
    for (const b of bindings) {
      for (const k of [b.key, b.mac]) if (k) bound.add(norm(k))
    }
  }
  assert.ok(bound.has(norm('Mod-b')), 'the formats are bound')
  for (const k of windowKeys) assert.ok(!bound.has(norm(k)), `${k} is the window's, not the editor's`)
})
