// Find (design.md 11.4): the page finds what Gocast's bar looks for,
// ignoring case, as the editor's positions.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { findIn, decorate } from '../src/find.ts'
import { noteEditorState } from '../src/editor.ts'

test('finds ignoring case, the matches apart', () => {
  assert.deepEqual(findIn('Milk, more milk, MILK', 'milk'), [[0, 4], [11, 15], [17, 21]])
  assert.deepEqual(findIn('aaaa', 'aa'), [[0, 2], [2, 4]])
  assert.deepEqual(findIn('anything', ''), [])
  assert.deepEqual(findIn('nothing here', 'milk'), [])
})

test('what regular expressions mean is looked for as it is', () => {
  assert.deepEqual(findIn('a.b axb (c) [d] \\e', '.'), [[1, 2]])
  assert.deepEqual(findIn('a.b axb (c) [d] \\e', '(c)'), [[8, 11]])
  assert.deepEqual(findIn('a.b axb (c) [d] \\e', '[d]'), [[12, 15]])
  assert.deepEqual(findIn('a.b axb (c) [d] \\e', '\\e'), [[16, 18]])
})

test('positions are the editor\'s: CJK, emoji, CRLF', () => {
  const state = noteEditorState('第一行\r\n买牛奶 🥛 牛奶\r\n')
  const text = state.doc.toString()
  const got = findIn(text, '牛奶')
  assert.deepEqual(got.map(([a, b]) => state.sliceDoc(a, b)), ['牛奶', '牛奶'])
  assert.deepEqual(findIn(text, '🥛').map(([a, b]) => state.sliceDoc(a, b)), ['🥛'])
  // A line break is one position in the editor.
  assert.deepEqual(findIn(text, '行\n买'), [[2, 5]])
})

test('the current match is marked apart', () => {
  const set = decorate({ ranges: [[0, 1], [2, 3], [9, 12]], current: 1 }, 5)
  const marks: string[] = []
  set.between(0, 5, (from, to, d) => void marks.push(`${from}-${to}:${d.spec.class}`))
  assert.deepEqual(marks, ['0-1:md-find', '2-3:md-find-current'])
})
