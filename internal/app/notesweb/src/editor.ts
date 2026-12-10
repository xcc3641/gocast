// The editor's extensions and keys (design.md 11.9, 11.13), apart from the
// page: the tests make the same states. The keymap leaves the window's keys
// (⌘N, ⌘P, ⌘K, ⌘F, ⌘1–9, Esc, ...) unhandled, so the page leaves them to
// Gocast's window. The keymap's shape follows Liubai's editor.ts (MIT,
// Copyright (c) 2026 echoVic).

import { Compartment, EditorSelection, EditorState, Prec, type Transaction, type Extension, type TransactionSpec } from '@codemirror/state'
import { EditorView, keymap, drawSelection, placeholder, type Command, type KeyBinding } from '@codemirror/view'
import { history, historyKeymap, defaultKeymap, insertNewlineKeepIndent } from '@codemirror/commands'
import { insertNewlineContinueMarkupCommand, deleteMarkupBackward } from '@codemirror/lang-markdown'
import { markdownLanguage, lineBreak } from './markdown.ts'
import { livePreview, composing } from './preview.ts'
import { findMatches } from './find.ts'
import { toggleInline, toggleHeading, toggleBlock, toggleCodeBlock, toggleTask, indentList, makeLink, halfWidthMark, type InlineFormat, type BlockKind } from './commands.ts'

// What the keys ask of Gocast: the clipboard's text (⌘L, ⇧⌘V), and a
// task ticked by ⌘↩ said out loud. The page sets them; tests leave them.
export const host = {
  clipboard: async (): Promise<string> => '',
  ticked: (_checked: boolean) => {},
}

// The keys of defaultKeymap the notes leave: Escape hides the window, ⌘↩
// and ⌘L and ⌘I are formats here, ⌘/ and ⌃A would write HTML comments.
const dropped = new Set(['Escape', 'Mod-Enter', 'Mod-i', 'Mod-/', 'Alt-A', 'Mod-u', 'Alt-u'])

// busy reports whether an input method composes: every key is its.
const busy = (view: EditorView) => view.composing || view.state.field(composing, false) === true

// run makes a command of a format: nothing while composing, else its
// transaction.
function run(make: (state: EditorState) => TransactionSpec | null): Command {
  return view => {
    if (busy(view)) return false
    const spec = make(view.state)
    if (spec) view.dispatch(spec)
    return true
  }
}

const inlineKey = (kind: InlineFormat) => run(s => toggleInline(s, kind))
const blockKey = (kind: BlockKind) => run(s => toggleBlock(s, kind))

// pastePlain pastes the clipboard's text as it is (⇧⌘V).
export let pastePlain: Command = () => false

// formatKeys are the format's keys (design.md 11.9).
export function formatKeys(paste: (view: EditorView, text: string) => void): KeyBinding[] {
  pastePlain = view => {
    if (busy(view)) return false
    host.clipboard().then(text => text && paste(view, text))
    return true
  }
  return [
    { key: 'Mod-b', run: inlineKey('bold'), preventDefault: true },
    { key: 'Mod-i', run: inlineKey('italic'), preventDefault: true },
    { key: 'Shift-Mod-s', run: inlineKey('strike'), preventDefault: true },
    { key: 'Mod-e', run: inlineKey('code'), preventDefault: true },
    {
      key: 'Mod-l',
      preventDefault: true,
      run: view => {
        if (busy(view)) return false
        const { state } = view
        host.clipboard().then(clip => {
          if (view.state !== state) return // typed meanwhile
          const spec = makeLink(state, clip)
          if (spec) view.dispatch(spec)
        })
        return true
      },
    },
    { key: 'Alt-Mod-1', run: run(s => toggleHeading(s, 1)), preventDefault: true },
    { key: 'Alt-Mod-2', run: run(s => toggleHeading(s, 2)), preventDefault: true },
    { key: 'Alt-Mod-3', run: run(s => toggleHeading(s, 3)), preventDefault: true },
    { key: 'Alt-Mod-c', run: run(toggleCodeBlock), preventDefault: true },
    { key: 'Shift-Mod-b', run: blockKey('quote'), preventDefault: true },
    { key: 'Shift-Mod-7', run: blockKey('ordered'), preventDefault: true },
    { key: 'Shift-Mod-8', run: blockKey('bullet'), preventDefault: true },
    { key: 'Shift-Mod-9', run: blockKey('task'), preventDefault: true },
    {
      key: 'Mod-Enter',
      preventDefault: true,
      run: view => {
        if (busy(view)) return false
        const r = toggleTask(view.state)
        if (r) {
          view.dispatch(r.spec)
          host.ticked(r.checked)
        }
        return true
      },
    },
    { key: 'Shift-Mod-v', run: view => pastePlain(view), preventDefault: true },
  ]
}

// listKeys continue a list with Enter, leave it on an empty item, take
// its mark off with Backspace, and indent it with Tab (lang-markdown's
// keymap; Liubai's indentList).
// An empty item ends its list on the first Enter (11.9), not making the
// list loose first as lang-markdown would by default.
const continueMarkup = insertNewlineContinueMarkupCommand({ nonTightLists: false })

// emptyItem is an item of a list with nothing in it, at a line's start: the
// one whose Enter ends its list.
const emptyItem = /^([-+*]|\d+[.)])( \[[ xX]\])?[ \t]*$/

// enter goes on with a list, or ends it on an empty item; a list that ends
// gets a blank line after it, else Markdown would take the next line into
// its last item.
const enter: Command = view => {
  if (busy(view)) return false
  const { state } = view, at = state.selection.main, line = state.doc.lineAt(at.head)
  const ends = at.empty && at.head === line.to && emptyItem.test(line.text) && line.number > 1 && /\S/.test(state.doc.line(line.number - 1).text)
  let tr: Transaction | null = null
  if (!continueMarkup({ state, dispatch: t => (tr = t) })) return insertNewlineKeepIndent(view)
  const done = tr as Transaction | null
  if (!done) return true
  const head = done.newSelection.main.head
  if (!ends || done.newDoc.lineAt(head).text !== '') {
    view.dispatch(done)
    return true
  }
  const gap = done.state.changes({ from: head, insert: state.lineBreak })
  view.dispatch({
    changes: done.changes.compose(gap),
    selection: EditorSelection.cursor(head + 1),
    userEvent: 'input',
    scrollIntoView: true,
  })
  return true
}

export const listKeys: KeyBinding[] = [
  { key: 'Enter', run: enter },
  { key: 'Backspace', run: v => !busy(v) && deleteMarkupBackward(v) },
  {
    key: 'Tab',
    preventDefault: true,
    run: v => {
      if (busy(v)) return false
      const spec = indentList(v.state, 1)
      if (spec) v.dispatch(spec)
      else v.dispatch(v.state.replaceSelection('\t'), { userEvent: 'input' })
      return true
    },
    shift: v => {
      if (busy(v)) return false
      const spec = indentList(v.state, -1)
      if (spec) v.dispatch(spec)
      return true
    },
  },
]

// fullWidthMarks makes a full-width mark an input method commits at a
// line's start Markdown's (as the old editor did).
const fullWidthMarks = EditorView.updateListener.of(u => {
  const typed = u.docChanged && u.transactions.some(tr => tr.isUserEvent('input.type'))
  const composed = u.startState.field(composing) && !u.state.field(composing)
  if (!(typed || composed) || busy(u.view)) return
  const spec = halfWidthMark(u.state)
  if (spec) queueMicrotask(() => u.view.state === u.state && u.view.dispatch(spec))
})

export const placeholderText = new Compartment()
export const contentLabel = new Compartment()

// noteExtensions are the editor's, for a note's text.
export function noteExtensions(text: string, keys: KeyBinding[] = formatKeys(() => {}), extra: Extension[] = []): Extension[] {
  return [
    ...extra,
    EditorState.lineSeparator.of(lineBreak(text)),
    // Text dropped takes the note's line break, as text pasted does
    // (paste.ts): another would be a character of the line.
    EditorView.clipboardInputFilter.of((text, state) => text.replace(/\r\n?|\n/g, state.lineBreak)),
    markdownLanguage.extension,
    history(),
    drawSelection(),
    EditorView.lineWrapping,
    livePreview(),
    findMatches(),
    fullWidthMarks,
    placeholderText.of(placeholder('')),
    contentLabel.of([]),
    EditorView.contentAttributes.of({
      spellcheck: 'false',
      autocorrect: 'off',
      autocapitalize: 'off',
      writingsuggestions: 'false',
      'aria-multiline': 'true',
    }),
    Prec.high(keymap.of([...keys, ...listKeys])),
    keymap.of([...historyKeymap.filter(b => !dropped.has(b.key ?? '')), ...defaultKeymap.filter(b => !dropped.has(b.key ?? ''))]),
  ]
}

// noteState is a state of the editor for a note's text, the caret at its
// end (design.md 11.4: a note first opened in a run).
export function noteEditorState(text: string, keys?: KeyBinding[], extra?: Extension[]): EditorState {
  const state = EditorState.create({ doc: text, extensions: noteExtensions(text, keys, extra) })
  return state.update({ selection: { anchor: state.doc.length } }).state
}
