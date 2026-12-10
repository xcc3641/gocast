// What the tests share: a state of the editor over a text, the caret where
// "|" is (and a selection between two), and running a command on it.

import type { EditorState, TransactionSpec } from '@codemirror/state'
import { noteEditorState } from '../src/editor.ts'
import { noteText } from '../src/markdown.ts'

// at makes a state of text, the selection where the | are: one for the
// caret, two for a selection.
export function at(text: string): EditorState {
  const a = text.indexOf('|')
  const b = text.indexOf('|', a + 1)
  const clean = text.replace(/\|/g, '')
  const state = noteEditorState(clean)
  if (a < 0) return state
  // Positions in the editor count a line break as one.
  const pos = (i: number) => clean.slice(0, i).replace(/\r\n/g, '\n').length
  const anchor = pos(a), head = b < 0 ? anchor : pos(b - 1)
  return state.update({ selection: { anchor, head } }).state
}

// show is the state's text with | at the selection's ends.
export function show(state: EditorState): string {
  const { from, to } = state.selection.main
  const text = state.doc.toString()
  return from === to ? text.slice(0, from) + '|' + text.slice(from) : text.slice(0, from) + '|' + text.slice(from, to) + '|' + text.slice(to)
}

export function apply(state: EditorState, spec: TransactionSpec | null): EditorState {
  if (!spec) return state
  return state.update(spec).state
}

// runCmd runs a command of CodeMirror's ({state, dispatch}) on state.
export function runCmd(state: EditorState, cmd: (t: { state: EditorState; dispatch: (tr: any) => void }) => boolean): EditorState {
  let out = state
  cmd({ state, dispatch: tr => (out = tr.state) })
  return out
}

export { noteText }
