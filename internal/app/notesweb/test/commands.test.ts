// The editing keys (design.md 11.9): lists go on with Enter and end on an
// empty item, Tab and ⇧Tab move items, ⌘↩ and a click tick tasks, the
// formats write Markdown; each is one undo step, none while composing.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { undo } from '@codemirror/commands'
import type { EditorState } from '@codemirror/state'
import { toggleInline, toggleHeading, toggleBlock, toggleCodeBlock, toggleTask, tickAt, indentList, makeLink, halfWidthMark } from '../src/commands.ts'
import { listKeys, formatKeys } from '../src/editor.ts'
import { setComposing } from '../src/preview.ts'
import { at, show, apply, runCmd, noteText } from './helpers.ts'

// key runs a binding of the editor's on a stand-in for the view.
function key(state: EditorState, name: string, shift = false, composing = false): EditorState {
  const binding = [...formatKeys(() => {}), ...listKeys].find(b => b.key === name)!
  let out = composing ? state.update({ effects: setComposing.of(true) }).state : state
  const view = { state: out, composing, dispatch: (...specs: any[]) => (out = out.update(...specs).state, view.state = out) }
  const fn = shift ? binding.shift! : binding.run!
  fn(view as any)
  return out
}

test('Enter continues a list, and ends it on an empty item', () => {
  let s = key(at('- one|'), 'Enter')
  assert.equal(show(s), '- one\n- |')
  s = key(s, 'Enter')
  assert.equal(show(s), '- one\n\n|')
  assert.equal(show(key(at('1. one|'), 'Enter')), '1. one\n2. |')
  assert.equal(show(key(at('- [x] done|'), 'Enter')), '- [x] done\n- [ ] |')
  assert.equal(show(key(at('> quote|'), 'Enter')), '> quote\n> |')
  // A nested empty item goes out a level; a CRLF note keeps its breaks.
  assert.equal(show(key(at('- a\n  - |'), 'Enter')), '- a\n- |')
  assert.equal(noteText(key(at('- one\r\n- |'), 'Enter')), '- one\r\n\r\n')
  // One undo step takes the ending back.
  assert.equal(show(runCmd(key(at('- one\n- |'), 'Enter'), undo)), '- one\n- |')
})

test('Enter keeps a line\'s indent and nothing more out of lists', () => {
  assert.equal(show(key(at('plain|'), 'Enter')), 'plain\n|')
  assert.equal(show(key(at('    code|'), 'Enter')), '    code\n    |')
})

test('Tab and ⇧Tab move a list item and its children', () => {
  let s = key(at('- a\n- b|\n  - c'), 'Tab')
  assert.equal(show(s), '- a\n  - b|\n    - c')
  s = key(s, 'Tab', true)
  assert.equal(show(s), '- a\n- b|\n  - c')
  // The first item of a list has nowhere to go in.
  assert.equal(show(key(at('- a|'), 'Tab')), '- a|')
  // Out of a list, Tab types a tab.
  assert.equal(show(key(at('x|'), 'Tab')), 'x\t|')
})

test('⌘↩ ticks the task at the caret, and a click its box, each one undo step', () => {
  let s = at('- [ ] milk|\n- [x] eggs')
  const r = toggleTask(s)!
  assert.equal(r.checked, true)
  s = apply(s, r.spec)
  assert.equal(noteText(s), '- [x] milk\n- [x] eggs')
  const c = tickAt(s, s.doc.line(2).from)!
  assert.equal(c.checked, false)
  s = apply(s, c.spec)
  assert.equal(noteText(s), '- [x] milk\n- [ ] eggs')
  s = runCmd(s, undo)
  assert.equal(noteText(s), '- [x] milk\n- [x] eggs')
  assert.equal(toggleTask(at('- not a task|')), null)
})

test('the inline formats wrap the selection, and unwrap it', () => {
  let s = apply(at('a |word| b'), toggleInline(at('a |word| b'), 'bold'))
  assert.equal(show(s), 'a **|word|** b')
  s = apply(s, toggleInline(s, 'bold'))
  assert.equal(show(s), 'a |word| b')
  assert.equal(show(apply(at('|x|'), toggleInline(at('|x|'), 'italic'))), '*|x|*')
  assert.equal(show(apply(at('|x|'), toggleInline(at('|x|'), 'strike'))), '~~|x|~~')
  assert.equal(show(apply(at('|x|'), toggleInline(at('|x|'), 'code'))), '`|x|`')
  // In a bold span, the caret only: its marks go.
  assert.equal(show(apply(at('**bo|ld**'), toggleInline(at('**bo|ld**'), 'bold'))), 'bo|ld')
})

test('headings, quotes, lists and code blocks toggle on the lines', () => {
  assert.equal(noteText(apply(at('title|'), toggleHeading(at('title|'), 2))), '## title')
  assert.equal(noteText(apply(at('## title|'), toggleHeading(at('## title|'), 2))), 'title')
  assert.equal(noteText(apply(at('# title|'), toggleHeading(at('# title|'), 3))), '### title')
  assert.equal(noteText(apply(at('|a\nb|'), toggleBlock(at('|a\nb|'), 'quote'))), '> a\n> b')
  assert.equal(noteText(apply(at('|a\nb|'), toggleBlock(at('|a\nb|'), 'ordered'))), '1. a\n2. b')
  assert.equal(noteText(apply(at('- a|'), toggleBlock(at('- a|'), 'task'))), '- [ ] a')
  assert.equal(noteText(apply(at('- a|'), toggleBlock(at('- a|'), 'bullet'))), 'a')
  assert.equal(noteText(apply(at('|x = 1|'), toggleCodeBlock(at('|x = 1|')))), '```\nx = 1\n```')
  assert.equal(noteText(apply(at('```\nx|\n```'), toggleCodeBlock(at('```\nx|\n```')))), 'x')
})

test('⌘L links the selection to the URL on the clipboard, and unlinks', () => {
  const s = at('see |docs|')
  assert.equal(noteText(apply(s, makeLink(s, 'https://go.dev'))), 'see [docs](https://go.dev)')
  assert.equal(makeLink(s, 'not a url'), null)
  const l = at('[do|cs](https://go.dev)')
  assert.equal(noteText(apply(l, makeLink(l, ''))), 'docs')
})

test('a format is one undo step', () => {
  let s = at('|word|')
  s = apply(s, toggleInline(s, 'bold'))
  s = apply(s, toggleInline(s, 'italic'))
  s = runCmd(s, undo)
  assert.equal(noteText(s), '**word**')
})

test('while an input method composes, the keys are its', () => {
  const s = at('- one|')
  assert.equal(show(key(s, 'Enter', false, true)), '- one|')
  assert.equal(show(key(at('|w|'), 'Mod-b', false, true)), '|w|')
})

test('a full-width mark at a line\'s start becomes Markdown\'s', () => {
  const s = at('＃|')
  assert.equal(noteText(apply(s, halfWidthMark(s))), '#')
  assert.equal(halfWidthMark(at('a＃|')), null)
})
