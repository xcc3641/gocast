// Paste (design.md 11.9, the brief): another app's HTML comes in as
// Markdown, plain text as it is, never as a block of code; a URL over a
// selection links it; a paste is one undo step.

import { test } from 'node:test'
import assert from 'node:assert/strict'
import domino from '@mixmark-io/domino'
import { undo } from '@codemirror/commands'
import { EditorView } from '@codemirror/view'
import type { EditorState } from '@codemirror/state'
import { htmlToMarkdown, pasteSpec } from '../src/paste.ts'
import { at, show, apply, runCmd, noteText } from './helpers.ts'

const parse = (html: string) => domino.createDocument(html) as unknown as Document

// Hugo's text of 2026-12-10 (hugo-1441.png), which the old editor made a
// block of code.
const hugo = `your prompts should feel a little delusional

• make this 100x faster
• delete half the codebase without breaking anything
• turn every bug we've ever fixed into a property test
• find all implicit invariants, formally prove them or find counterexamples
– we need to go way faster. way, way, way, way, way, way faster. impress me. i believe in u big dawg

后续用中文回复我`

test('plain text pastes as it is: the acceptance text', () => {
  const state = apply(at('|'), pasteSpec(at('|'), '', hugo, parse))
  assert.equal(noteText(state), hugo)
  // Each line its own; nothing of it code.
  for (const line of hugo.split('\n')) assert.ok(!line.startsWith('    ') && !line.startsWith('```'))
})

test('plain text with indented lines stays as typed, not fenced', () => {
  const text = '    four spaces\n\ttab\n```not a fence opener'
  const state = apply(at('a|'), pasteSpec(at('a|'), '', text, parse))
  assert.equal(noteText(state), 'a' + text)
})

test('HTML copied from a page becomes Markdown', () => {
  const html = '<h2>Title</h2><p>Some <b>bold</b> and <i>italic</i> and <a href="https://x.example/">a link</a>.</p><ul><li>one</li><li>two</li></ul><pre><code class="language-go">fmt.Println(1)\n</code></pre>'
  const md = htmlToMarkdown(html, 'Title\nSome bold and italic and a link.\none\ntwo\nfmt.Println(1)', parse)
  assert.equal(md, '## Title\n\nSome **bold** and *italic* and [a link](https://x.example/).\n\n- one\n- two\n\n```go\nfmt.Println(1)\n```')
})

test('HTML that says no more than its text pastes the text', () => {
  const plain = 'line one\nline two'
  const md = htmlToMarkdown('<div>line one</div><div>line two</div>', plain, parse)
  assert.equal(md, plain)
})

test('the acceptance text copied as HTML keeps its lines', () => {
  const html = hugo.split('\n').map(l => (l ? `<p>${l}</p>` : '')).join('')
  const md = htmlToMarkdown(html, hugo, parse)
  const lines = md.split('\n').filter(Boolean)
  assert.deepEqual(lines, hugo.split('\n').filter(Boolean))
})

test('a table pastes as a GFM table', () => {
  const html = '<table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table>'
  assert.equal(htmlToMarkdown(html, 'a\tb\n1\t2', parse), '| a | b |\n| --- | --- |\n| 1 | 2 |')
})

test('a URL over a selection links it', () => {
  const state = at('see |docs| here')
  const next = apply(state, pasteSpec(state, '', 'https://go.dev/doc', parse))
  assert.equal(noteText(next), 'see [docs](https://go.dev/doc) here')
})

test('a URL with no selection pastes as text', () => {
  const state = at('see |')
  assert.equal(noteText(apply(state, pasteSpec(state, '', 'https://go.dev', parse))), 'see https://go.dev')
})

test('a paste is one undo step', () => {
  let state = at('a|')
  state = apply(state, pasteSpec(state, '', 'x\ny', parse))
  state = apply(state, pasteSpec(state, '', 'z', parse))
  state = runCmd(state, undo)
  assert.equal(show(state), 'ax\ny|')
  state = runCmd(state, undo)
  assert.equal(show(state), 'a|')
})

test('text dropped takes the note\'s line break', () => {
  // As CodeMirror drops text (dropText): through the clipboard's input
  // filters, then inserted as the note's lines.
  const drop = (state: EditorState, text: string) => {
    const filtered = state.facet(EditorView.clipboardInputFilter).reduce((t, f) => f(t, state), text)
    return state.update({ changes: { from: state.doc.length, insert: filtered }, userEvent: 'input.drop' }).state
  }
  const lf = drop(at('a\n|'), 'x\r\ny\rz')
  assert.equal(noteText(lf), 'a\nx\ny\nz')
  assert.equal(lf.doc.lines, 4)
  const crlf = drop(at('a\r\n|'), 'x\ny\r\nz')
  assert.equal(noteText(crlf), 'a\r\nx\r\ny\r\nz')
  assert.equal(crlf.doc.lines, 4)
})
