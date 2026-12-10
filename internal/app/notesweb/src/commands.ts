// The format commands (design.md 11.9): each takes the editor's state and
// gives the transaction that formats, or null for nothing to do. They
// write Markdown into the text, as typing it would; a command's change is
// one undo step. Adapted from Liubai's editing.ts (MIT, Copyright (c) 2026
// echoVic): wrapSelection, blockFormat, codeBlock and indentList.

import { EditorSelection, type EditorState, type TransactionSpec, type ChangeSpec } from '@codemirror/state'
import { isolateHistory } from '@codemirror/commands'
import type { SyntaxNode } from '@lezer/common'
import { fullTree, listItemAt, ancestor } from './markdown.ts'

const format = (spec: TransactionSpec): TransactionSpec => ({
  ...spec,
  userEvent: spec.userEvent ?? 'input.format',
  annotations: isolateHistory.of('full'),
  scrollIntoView: true,
})

// The inline formats: their mark, and the node of the syntax tree a span
// of it is.
export const inline = {
  bold: { mark: '**', node: 'StrongEmphasis', marks: 'EmphasisMark' },
  italic: { mark: '*', node: 'Emphasis', marks: 'EmphasisMark' },
  strike: { mark: '~~', node: 'Strikethrough', marks: 'StrikethroughMark' },
  code: { mark: '`', node: 'InlineCode', marks: 'CodeMark' },
} as const

export type InlineFormat = keyof typeof inline

// spanAround is the span of format kind holding from to to, null for none.
function spanAround(state: EditorState, kind: InlineFormat, from: number, to: number): SyntaxNode | null {
  const tree = fullTree(state, to)
  for (const [pos, side] of [[from, 1], [from, -1], [to, -1]] as const) {
    for (let n: SyntaxNode | null = tree.resolveInner(pos, side); n; n = n.parent) {
      if (n.name === inline[kind].node && n.from <= from && n.to >= to) return n
    }
  }
  return null
}

// toggleInline makes the selection kind (⌘B, ⌘I, ⇧⌘S, ⌘E), or takes it
// off where it is: in a span of it, its marks go; else the marks go around
// the selection, the caret between them for none.
export function toggleInline(state: EditorState, kind: InlineFormat): TransactionSpec {
  const { from, to } = state.selection.main
  const span = spanAround(state, kind, from, to)
  if (span) {
    const marks = span.getChildren(inline[kind].marks)
    if (marks.length >= 2) {
      const open = marks[0], close = marks[marks.length - 1]
      const changes = state.changes([{ from: open.from, to: open.to }, { from: close.from, to: close.to }])
      return format({ changes, selection: state.selection.map(changes) })
    }
  }
  return format(wrapSelection(state, inline[kind].mark))
}

// wrapSelection puts open and close around the selection, or takes them
// off where they are around it already.
export function wrapSelection(state: EditorState, open: string, close = open): TransactionSpec {
  const { from, to } = state.selection.main, selected = state.sliceDoc(from, to)
  if (from >= open.length && state.sliceDoc(from - open.length, from) === open && state.sliceDoc(to, to + close.length) === close) {
    return {
      changes: [{ from: from - open.length, to: from }, { from: to, to: to + close.length }],
      selection: { anchor: from - open.length, head: to - open.length },
    }
  }
  const wrapped = selected.length >= open.length + close.length && selected.startsWith(open) && selected.endsWith(close)
  const insert = wrapped ? selected.slice(open.length, -close.length) : open + selected + close
  const anchor = from + (wrapped ? 0 : open.length)
  return { changes: { from, to, insert }, selection: { anchor, head: anchor + (wrapped ? insert.length : selected.length) } }
}

// selectedLines are the lines the selection is on: a selection ending at
// a line's start leaves that line out.
function selectedLines(state: EditorState) {
  const { from, to, empty } = state.selection.main
  const first = state.doc.lineAt(from).number
  const last = state.doc.lineAt(Math.max(from, to - (empty ? 0 : 1))).number
  return Array.from({ length: last - first + 1 }, (_, i) => state.doc.line(first + i))
}

// The marks a line's text may start with: quotes, then a list item's.
const quotePrefix = /^(?:[ \t]*>[ \t]?)*/
const itemPrefix = /^[ \t]*(?:[-+*]|\d{1,9}[.)])(?:[ \t]+\[[ xX]\])?(?:[ \t]+|$)/

// toggleHeading makes the selected lines headings of level (⌥⌘1–3), or
// text again where all are already.
export function toggleHeading(state: EditorState, level: number): TransactionSpec {
  const lines = selectedLines(state)
  const parts = lines.map(line => {
    const quote = quotePrefix.exec(line.text)![0]
    const item = itemPrefix.exec(line.text.slice(quote.length))?.[0] ?? ''
    const at = quote.length + item.length
    const rest = line.text.slice(at)
    const mark = /^[ \t]*#{1,6}(?:[ \t]+|$)/.exec(rest)?.[0] ?? ''
    const current = /#+/.exec(mark)?.[0].length ?? 0
    return { line, at, mark, current, empty: !rest.trim() }
  })
  const off = parts.every(p => p.empty || p.current === level)
  const changes = state.changes(parts.filter(p => !p.empty || lines.length === 1).map(p => ({
    from: p.line.from + p.at,
    to: p.line.from + p.at + p.mark.length,
    insert: off ? '' : '#'.repeat(level) + ' ',
  })))
  return format({ changes, selection: state.selection.map(changes, 1) })
}

export type BlockKind = 'quote' | 'bullet' | 'ordered' | 'task'

// toggleBlock makes the selected lines a quote (⇧⌘B) or a list (⇧⌘7, 8,
// 9), or takes the format off where all of them have it. A list item
// turned into another kind of list keeps its text.
export function toggleBlock(state: EditorState, kind: BlockKind): TransactionSpec {
  const lines = selectedLines(state)
  const own = {
    quote: /^[ \t]*>[ \t]?/,
    bullet: /^[ \t]*[-+*][ \t]+(?!\[[ xX]\])/,
    ordered: /^[ \t]*\d{1,9}[.)][ \t]+/,
    task: /^[ \t]*[-+*][ \t]+\[[ xX]\][ \t]*/,
  }[kind]
  const remove = lines.every(l => !l.text.trim() || own.test(l.text))
  let n = 0
  const changes: ChangeSpec[] = []
  for (const line of lines) {
    if (!line.text.trim() && lines.length > 1) continue
    const indent = /^[ \t]*/.exec(line.text)![0]
    const body = line.text.slice(indent.length)
    const old = kind === 'quote'
      ? (/^>[ \t]?/.exec(body)?.[0] ?? '')
      : (/^(?:[-+*][ \t]+(?:\[[ xX]\][ \t]*)?|\d{1,9}[.)][ \t]+)/.exec(body)?.[0] ?? '')
    n++
    const prefix = remove ? '' : { quote: '> ', bullet: '- ', ordered: `${n}. `, task: '- [ ] ' }[kind]
    if (old === prefix) continue
    changes.push({ from: line.from + indent.length, to: line.from + indent.length + old.length, insert: prefix })
  }
  const set = state.changes(changes)
  return format({ changes: set, selection: state.selection.map(set, 1) })
}

// toggleCodeBlock puts the selected lines in a block of code (⌥⌘C), the
// fence longer than any run of backticks in them; in a block of code, its
// fences go.
export function toggleCodeBlock(state: EditorState): TransactionSpec {
  const { from, to } = state.selection.main
  const br = state.lineBreak
  const tree = fullTree(state, to)
  const block = ancestor(tree.resolveInner(from, 1), 'FencedCode') ?? ancestor(tree.resolveInner(from, -1), 'FencedCode')
  if (block) {
    const first = state.doc.lineAt(block.from), last = state.doc.lineAt(block.to)
    const marks = block.getChildren('CodeMark')
    const closed = marks.length > 1 && last.number > first.number
    const changes: ChangeSpec[] = [{ from: first.from, to: Math.min(first.to + br.length, state.doc.length) }]
    if (closed) changes.push({ from: state.doc.line(last.number - 1).to, to: last.to })
    const set = state.changes(changes)
    return format({ changes: set, selection: state.selection.map(set, 1) })
  }
  const lines = selectedLines(state)
  const start = lines[0].from, end = lines[lines.length - 1].to
  const text = state.sliceDoc(start, end)
  const fence = '`'.repeat(Math.max(3, ...[...text.matchAll(/`+/g)].map(m => m[0].length + 1)))
  const insert = fence + br + text + br + fence
  const head = start + fence.length + br.length
  return format({
    changes: { from: start, to: end, insert },
    selection: text ? EditorSelection.range(head, head + text.length) : EditorSelection.cursor(head),
  })
}

// The mark of a task, in the first line of a list item.
const taskBox = /^((?:[ \t]*>[ \t]?)*[ \t]*[-+*][ \t]+\[)([ xX])\]/

// toggleTask ticks or unticks the tasks of the selected lines (⌘↩), all as
// the first one becomes; checked is what it became, null for no task.
export function toggleTask(state: EditorState): { spec: TransactionSpec; checked: boolean } | null {
  const tasks = selectedLines(state).flatMap(line => {
    const m = taskBox.exec(line.text)
    return m ? [{ at: line.from + m[1].length, on: m[2] !== ' ' }] : []
  })
  if (!tasks.length) return null
  const checked = !tasks[0].on
  const changes = state.changes(tasks.filter(t => t.on !== checked).map(t => ({ from: t.at, to: t.at + 1, insert: checked ? 'x' : ' ' })))
  return { spec: format({ changes, selection: state.selection.map(changes), userEvent: 'input.task' }), checked }
}

// tickAt ticks or unticks the task whose box is at pos (a click on it).
export function tickAt(state: EditorState, pos: number): { spec: TransactionSpec; checked: boolean } | null {
  const line = state.doc.lineAt(pos)
  const m = taskBox.exec(line.text)
  if (!m) return null
  const at = line.from + m[1].length, checked = m[2] === ' '
  return {
    spec: { changes: { from: at, to: at + 1, insert: checked ? 'x' : ' ' }, userEvent: 'input.task', annotations: isolateHistory.of('full') },
    checked,
  }
}

// indentList moves the list items of the selection a level in (Tab,
// direction 1) or out (⇧Tab, -1), with the items in them; null where the
// selection is in no list.
export function indentList(state: EditorState, direction: 1 | -1): TransactionSpec | null {
  const { from, to } = state.selection.main
  if (!listItemAt(state, from)) return null
  const roots: SyntaxNode[] = []
  const last = state.doc.lineAt(Math.max(from, to - 1)).number
  for (let l = state.doc.lineAt(from).number; l <= last; l++) {
    const item = listItemAt(state, state.doc.line(l).from)
    if (item && !roots.some(r => r.from <= item.from && r.to >= item.to)) roots.push(item)
  }
  const markerWidth = (node: SyntaxNode) =>
    /^([-+*]|\d+[.)])[ \t]+/.exec(state.sliceDoc(node.from, state.doc.lineAt(node.from).to))?.[0].length || 2
  const changes: ChangeSpec[] = []
  for (const item of roots) {
    const line = state.doc.lineAt(item.from)
    const indent = /^[ \t]*/.exec(line.text)![0].length
    const parent = item.parent?.parent?.name === 'ListItem' ? item.parent.parent : null
    const previous = item.prevSibling
    if (direction > 0 && previous?.name !== 'ListItem') continue // the first item of its list stays
    if (direction < 0 && !parent && indent === 0) continue
    const width = direction < 0 && parent ? markerWidth(parent) : previous?.name === 'ListItem' ? markerWidth(previous) : markerWidth(item)
    for (let l = line.number; l <= state.doc.lineAt(item.to).number; l++) {
      const child = state.doc.line(l), spaces = /^[ \t]*/.exec(child.text)![0].length
      const remove = direction < 0 ? Math.min(width, indent, spaces) : 0
      if (direction > 0 && !child.text.trim()) continue
      changes.push({ from: child.from, to: child.from + remove, insert: direction > 0 ? ' '.repeat(width) : '' })
    }
  }
  const set = state.changes(changes)
  return { changes: set, selection: state.selection.map(set, 1), userEvent: 'input.indent' }
}

// safeURL reports whether url is one a link may open: http, https or
// mailto, one word.
export function oneURL(s: string): string {
  s = s.trim()
  if (!s || /\s/.test(s)) return ''
  return /^(https?:\/\/|mailto:)./i.test(s) ? s : ''
}

// linkAt is the link around the selection, null for none.
export function linkAt(state: EditorState): { from: number; to: number; text: string } | null {
  const { from, to } = state.selection.main
  const tree = fullTree(state, to)
  const link = ancestor(tree.resolveInner(from, 1), 'Link') ?? ancestor(tree.resolveInner(from, -1), 'Link')
  if (!link || link.to < to) return null
  const close = link.getChildren('LinkMark').find(m => state.sliceDoc(m.from, m.to) === ']')
  return { from: link.from, to: link.to, text: close ? state.sliceDoc(link.from + 1, close.from) : state.sliceDoc(link.from, link.to) }
}

// linkText is a URL as a link's destination: in <> if it has what would
// end it.
function destination(url: string) {
  return /[\s()<>]/.test(url) ? '<' + url.replace(/>/g, '%3E') + '>' : url
}

// makeLink links the selection (⌘L): to itself when it is a URL, else to
// the URL on the clipboard; in a link with no URL to link to, the link
// goes and its text stays.
export function makeLink(state: EditorState, clipboard: string): TransactionSpec | null {
  const { from, to } = state.selection.main
  const selected = state.sliceDoc(from, to)
  const url = oneURL(selected) || oneURL(clipboard)
  const link = linkAt(state)
  if (from === to || !url) {
    if (!link) return null
    return format({ changes: { from: link.from, to: link.to, insert: link.text }, selection: { anchor: link.from, head: link.from + link.text.length } })
  }
  return format(linkSpec(state, url))
}

// linkSpec links the selection to url: [selection](url).
export function linkSpec(state: EditorState, url: string): TransactionSpec {
  const { from, to } = state.selection.main
  const text = state.sliceDoc(from, to).replace(/[\[\]\\]/g, '\\$&')
  const insert = '[' + text + '](' + destination(url) + ')'
  return { changes: { from, to, insert }, selection: { anchor: from + 1, head: from + 1 + text.length } }
}

// The full-width marks a Chinese input method types, by the Markdown mark
// they stand for at the start of a line.
const halfWidth: Record<string, string> = { '＃': '#', '＞': '>', '－': '-', '＊': '*', '·': '`', '｀': '`' }

// halfWidthMark makes a full-width mark just typed before the caret at
// the start of a line, after marks alone, Markdown's: then the space
// after it makes the heading, quote or list it makes typed in ASCII.
export function halfWidthMark(state: EditorState): TransactionSpec | null {
  const { head, empty } = state.selection.main
  if (!empty || head === 0) return null
  const line = state.doc.lineAt(head)
  const before = state.sliceDoc(line.from, head)
  const last = before.slice(-1)
  const half = halfWidth[last]
  if (!half) return null
  for (const ch of before.slice(0, -1)) {
    if (!halfWidth[ch] && !'#>-*` \t'.includes(ch)) return null
  }
  return { changes: { from: head - 1, to: head, insert: half }, userEvent: 'input.type' }
}
