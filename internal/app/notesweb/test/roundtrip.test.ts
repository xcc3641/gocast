// The editor gives back the file's text byte for byte (design.md 11.13):
// what it was opened with, whatever its line breaks, spaces and marks.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { noteEditorState } from '../src/editor.ts'
import { noteText, lineBreak } from '../src/markdown.ts'
import { pasteText } from '../src/paste.ts'

const corpus: Record<string, string> = {
  empty: '',
  'no final newline': '# Title\nbody',
  'final newline': '# Title\nbody\n',
  'two final newlines': 'body\n\n',
  crlf: '# Title\r\n\r\n- one\r\n- two\r\n',
  'crlf no final': 'a\r\nb',
  'mixed breaks': 'a\r\nb\nc\r\n',
  'lone cr': 'a\rb\nc',
  bom: '\uFEFF# Title\nbody\n',
  'trailing spaces': 'line with two  \nnext\t\n   \n',
  tabs: '\tindented code\n- item\n\t- nested with tab\n',
  rules: 'a\n\n***\n\n---\n\n___\n\n* * *\n',
  setext: 'Title\n=====\n\nSub\n---\n',
  'nested lists': '- a\n  - b\n    - c\n      1. d\n      2) e\n- [ ] task\n- [x] done\n  * star\n  + plus\n',
  quotes: '> one\n>\n> > two\n> - list in quote\n',
  code: '```js\nconst a = 1;  \n\n\tfoo()\n```\n\n~~~\ntilde\n~~~\n    indented\n',
  table: '| a | b |\n|:--|--:|\n| 1 | 2 |\n',
  html: '<div>\n<b>x</b>\n</div>\n<!-- comment -->\n',
  escapes: '\\*not em\\* \\# no heading &amp; entity &copy;\n',
  cjk: '# 标题\n\n中文段落，**加粗**和`代码`。\n- 列表\n',
  emoji: '👍🏽 family 👨‍👩‍👧 flags 🇯🇵\n',
  'nbsp and zero width': 'a\u00a0b\u200bc\u2028d\n',
  links: '[text](https://example.com "title") <https://x.y> https://bare.example\n[ref]: https://r.example\n',
}

for (const [name, text] of Object.entries(corpus)) {
  test(`round trip: ${name}`, () => {
    const state = noteEditorState(text)
    assert.equal(noteText(state), text)
  })
}

test('an edit keeps the other lines and the line break', () => {
  const text = 'one\r\ntwo\r\n'
  let state = noteEditorState(text)
  state = state.update(state.replaceSelection('x')).state
  assert.equal(noteText(state), 'one\r\ntwo\r\nx')
  // A paste's line breaks become the file's.
  state = state.update(pasteText(state, 'p\nq')).state
  assert.equal(noteText(state), 'one\r\ntwo\r\nxp\r\nq')
})

test('lineBreak is CRLF only where every line ends so', () => {
  assert.equal(lineBreak('a\r\nb\r\n'), '\r\n')
  assert.equal(lineBreak('a\r\nb\n'), '\n')
  assert.equal(lineBreak('a\nb'), '\n')
})
