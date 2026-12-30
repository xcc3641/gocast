import test from 'node:test'
import assert from 'node:assert/strict'
import { undo } from '@codemirror/commands'
import { at, show, runCmd, noteText } from './helpers.ts'
import { replaceText, placeIn } from '../src/replace.ts'
import { noteEditorState } from '../src/editor.ts'

const put = (from: string, to: string) => show(at(from).update(replaceText(at(from), to)!).state)

test('a text put in place of another is that text, the caret with its line', () => {
  // The caret's line moved, unchanged.
  assert.equal(put('a\nb|b\nc', 'new\na\nbb\nc'), 'new\na\nb|b\nc')
  // The line changed after the caret, before it, and around it.
  assert.equal(put('a\nmi|lk\nc', 'a\nmilk and eggs\nc'), 'a\nmi|lk and eggs\nc')
  assert.equal(put('a\nmi|lk\nc', 'a\nthe milk\nc'), 'a\nthe mi|lk\nc')
  // The line gone: the start of the next still there; none, the end.
  assert.equal(put('a\nb|b\nc\nd', 'a\nd'), 'a\n|d')
  assert.equal(put('a\nb|b', 'a'), 'a|')
  assert.equal(put('a\nbb\nc|', 'a\nbb\nc\nadded\n'), 'a\nbb\nc|\nadded\n')
})

test('any text can be put in place of any other', () => {
  // Every pair of short texts over few lines, the breaks at the ends too.
  const lines = ['', 'a', 'b']
  const texts: string[] = ['']
  for (const x of lines) for (const y of lines) for (const z of lines) texts.push(x, `${x}\n${y}`, `${x}\n${y}\n${z}`, `${x}\n${y}\n${z}\n${x}`)
  for (const from of texts) {
    for (const to of texts) {
      const s = noteEditorState(from)
      const after = s.update(replaceText(s, to)!).state
      assert.equal(noteText(after), to, JSON.stringify([from, to]))
    }
  }
})

test('CRLF stays, and another kind of break asks for a new state', () => {
  const s = noteEditorState('a\r\nb\r\n')
  assert.equal(noteText(s.update(replaceText(s, 'a\r\nx\r\nb\r\n')!).state), 'a\r\nx\r\nb\r\n')
  assert.equal(replaceText(s, 'a\nb\n'), null)
  assert.equal(placeIn(at('a\nb|b\n'), noteEditorState('x\r\na\r\nbb\r\n')), 5)
})

test('undo undoes what was typed here, not what came', () => {
  let s = at('a\nb|\nc')
  s = s.update({ changes: { from: 3, insert: '!' }, userEvent: 'input.type' }).state
  s = s.update(replaceText(s, 'new\na\nb!\nc')!).state
  assert.equal(noteText(runCmd(s, undo)), 'new\na\nb\nc')
})
