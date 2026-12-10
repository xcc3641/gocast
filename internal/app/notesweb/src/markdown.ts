// The Markdown the editor parses (CommonMark with GitHub's tables, task
// lists, strikethrough and bare links), and what the rest reads of it:
// the line break a note's file uses, the list item at a place.

import { EditorState, type Extension } from '@codemirror/state'
import { syntaxTree, ensureSyntaxTree } from '@codemirror/language'
import { markdownLanguage } from '@codemirror/lang-markdown'
import type { SyntaxNode, Tree } from '@lezer/common'

export { markdownLanguage }

// lineBreak is the line break of a note's text: "\r\n" where every line
// ends so, else "\n". The editor splits lines at it only and joins them
// with it, so that the text it gives back is the file's, byte for byte:
// a lone "\r" (a file with both) stays a character of its line.
export function lineBreak(text: string): '\n' | '\r\n' {
  const crlf = text.split('\r\n').length - 1
  if (crlf === 0) return '\n'
  const lf = text.split('\n').length - 1
  return lf === crlf ? '\r\n' : '\n'
}

// noteState is the editor's state of a note's text, with extensions.
export function noteState(text: string, extensions: Extension[] = [], selection?: { anchor: number; head?: number }): EditorState {
  return EditorState.create({
    doc: text,
    selection,
    extensions: [EditorState.lineSeparator.of(lineBreak(text)), markdownLanguage.extension, ...extensions],
  })
}

// noteText is the note's text as its file has it.
export function noteText(state: EditorState): string {
  return state.sliceDoc(0, state.doc.length)
}

// fullTree is the syntax tree as far as pos, parsed now if it is not yet
// (a command acts on what is under the caret).
export function fullTree(state: EditorState, pos = state.doc.length): Tree {
  return ensureSyntaxTree(state, pos, 200) || syntaxTree(state)
}

// listItemAt is the list item of the line at pos, null for none: the one
// whose mark the line starts with, past its indent and quote marks (the
// indent of a nested item is its parent's).
export function listItemAt(state: EditorState, pos: number): SyntaxNode | null {
  const line = state.doc.lineAt(pos)
  const tree = fullTree(state, line.to)
  const lead = /^[\s>]*/.exec(line.text)![0].length
  for (let n: SyntaxNode | null = tree.resolveInner(Math.min(line.from + lead + 1, line.to), -1); n; n = n.parent) {
    if (n.name === 'ListItem') return n
  }
  return null
}

// ancestor is the nearest node named name around n (n itself too).
export function ancestor(n: SyntaxNode | null, name: string): SyntaxNode | null {
  for (; n; n = n.parent) if (n.name === name) return n
  return null
}
