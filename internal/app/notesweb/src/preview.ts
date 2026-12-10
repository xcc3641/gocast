// Live preview (design.md 11.13): the Markdown is the text, styled as it
// reads, its marks hidden but where the caret is. Lines take their
// block's look from line decorations (headings, code, quotes, lists,
// rules, blank lines), marks are hidden by replacing them with nothing, a
// list's marks by their bullet, number or check box.
//
// While an input method composes, nothing changes: the decorations only
// follow the text, and are made again once as the composition ends (11.9;
// Liubai's editor.ts, MIT, Copyright (c) 2026 echoVic, does the same).

import { StateField, StateEffect, type EditorState, type Range, type Extension, type Text } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate, WidgetType } from '@codemirror/view'
import { syntaxTree } from '@codemirror/language'
import type { SyntaxNode } from '@lezer/common'

// --- Composing ---

export const setComposing = StateEffect.define<boolean>()

// composing is whether an input method composes in the editor.
export const composing = StateField.define<boolean>({
  create: () => false,
  update(value, tr) {
    for (const e of tr.effects) if (e.is(setComposing)) value = e.value
    return value
  },
})

// settle ends the composition a state says goes on when no input method
// composes in the view (viewComposing false): the state of a note left
// while one composed, shown again. Its effects, none when there is
// nothing to end.
export function settle(state: EditorState, viewComposing: boolean): StateEffect<boolean>[] {
  return !viewComposing && state.field(composing, false) ? [setComposing.of(false)] : []
}

// composingEvents follow the input method: its end waits for the editor
// to take the composed text first.
const composingEvents = EditorView.domEventHandlers({
  compositionstart(_e, view) {
    if (!view.state.field(composing)) view.dispatch({ effects: setComposing.of(true) })
    return false
  },
  compositionend(_e, view) {
    setTimeout(() => {
      if (view.state.field(composing)) view.dispatch({ effects: setComposing.of(false) })
    }, 0)
    return false
  },
})

// --- What the page is told ---

// labels are the names of the check boxes (copy.md 16.9), from Go.
export const labels = { todoDone: 'To-do, done', todoOpen: 'To-do, not done' }

// relabel makes the decorations again, the labels changed.
export const relabel = StateEffect.define<null>()

// tick is called as a check box is clicked, with where its item starts.
export const hooks = { tick: (_view: EditorView, _pos: number) => {} }

// --- Widgets ---

const checkSVG = '<svg viewBox="0 0 14 14" aria-hidden="true"><path d="M3.6 7.3l2.3 2.3 4.5-5" fill="none" stroke="#fff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>'

// Marker draws a list item's mark in its cell: a bullet, a number, or a
// check box, which is one to a screen reader too.
class Marker extends WidgetType {
  readonly kind: 'bullet' | 'number' | 'task'
  readonly text: string
  readonly checked: boolean
  readonly label: string
  constructor(kind: 'bullet' | 'number' | 'task', text: string, checked: boolean, label: string) {
    super()
    this.kind = kind
    this.text = text
    this.checked = checked
    this.label = label
  }
  eq(o: Marker) {
    return o.kind === this.kind && o.text === this.text && o.checked === this.checked && o.label === this.label
  }
  toDOM(view: EditorView) {
    const el = document.createElement('span')
    el.className = 'md-marker md-marker-' + this.kind
    if (this.kind !== 'task') {
      el.textContent = this.text
      el.setAttribute('aria-hidden', 'true')
      return el
    }
    if (this.checked) el.classList.add('md-checked')
    el.setAttribute('role', 'checkbox')
    el.setAttribute('aria-checked', String(this.checked))
    el.setAttribute('aria-label', this.label)
    const box = el.appendChild(document.createElement('span'))
    box.className = 'md-box'
    if (this.checked) box.innerHTML = checkSVG
    // The caret stays where it is: the click only ticks.
    el.addEventListener('mousedown', e => e.preventDefault())
    el.addEventListener('click', e => {
      e.preventDefault()
      hooks.tick(view, view.posAtDOM(el))
    })
    return el
  }
  ignoreEvent() {
    return this.kind === 'task'
  }
}

// --- Decorations ---

const hide = Decoration.replace({})
const markDeco = Decoration.mark({ class: 'md-mark' })
const inlineClass: Record<string, [string, string]> = {
  Emphasis: ['md-em', 'EmphasisMark'],
  StrongEmphasis: ['md-strong', 'EmphasisMark'],
  Strikethrough: ['md-strike', 'StrikethroughMark'],
  InlineCode: ['md-icode', 'CodeMark'],
}
const inlineDeco: Record<string, Decoration> = Object.fromEntries(Object.entries(inlineClass).map(([k, [cls]]) => [k, Decoration.mark({ class: cls })]))

// What a line looks like, gathered from the blocks it is in.
interface LineLook {
  heading?: number
  setext?: boolean
  code?: boolean
  codeFirst?: boolean
  codeLast?: boolean
  fence?: boolean // a fence hidden: a bar of 10
  quote: number
  quoteFirst?: boolean
  quoteLast?: boolean
  list: number // how deep in lists
  item?: boolean // the first line of a list item
  done?: boolean
  rule?: boolean
}

const bullets = ['•', '◦', '▪']

function alpha(n: number): string {
  let s = ''
  for (; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(97 + ((n - 1) % 26)) + s
  return s || 'a'
}

function roman(n: number): string {
  const table: [number, string][] = [[1000, 'm'], [900, 'cm'], [500, 'd'], [400, 'cd'], [100, 'c'], [90, 'xc'], [50, 'l'], [40, 'xl'], [10, 'x'], [9, 'ix'], [5, 'v'], [4, 'iv'], [1, 'i']]
  let s = ''
  for (const [v, r] of table) for (; n >= v; n -= v) s += r
  return s || 'i'
}

// ordinal is item n's number at depth: 1., a., i., then 1. again (11.4).
function ordinal(n: number, depth: number): string {
  const k = (depth - 1) % 3
  return (k === 0 ? String(n) : k === 1 ? alpha(n) : roman(n)) + '.'
}

const blank = /^[ \t]*$/
const quoteOnly = /^(?:[ \t]*>)+[ \t]*$/

function depthOf(node: SyntaxNode): number {
  let d = 0
  for (let n: SyntaxNode | null = node; n; n = n.parent) if (n.name === 'ListItem') d++
  return d
}

function skipSpace(doc: Text, pos: number, end: number): number {
  while (pos < end && /[ \t]/.test(doc.sliceString(pos, pos + 1))) pos++
  return pos
}

// inList reports whether line n of the text is in a list item.
function inList(state: EditorState, n: number): boolean {
  if (n < 1) return false
  const line = state.doc.line(n)
  if (blank.test(line.text)) return false
  for (let node: SyntaxNode | null = syntaxTree(state).resolveInner(skipSpace(state.doc, line.from, line.to), 1); node; node = node.parent) {
    if (node.name === 'ListItem') return true
  }
  return false
}

// build makes the decorations of the text from from to to.
export function build(state: EditorState, from: number, to: number): DecorationSet {
  const doc = state.doc
  const out: Range<Decoration>[] = []
  const hides: { from: number; to: number; deco: Decoration }[] = []
  const looks = new Map<number, LineLook>()
  const look = (n: number) => {
    let l = looks.get(n)
    if (!l) looks.set(n, (l = { quote: 0, list: 0 }))
    return l
  }
  const sel = state.selection.ranges
  const touches = (a: number, b: number) => sel.some(r => r.from <= b && r.to >= a)
  const caretOn = (line: { from: number; to: number }) => touches(line.from, line.to)
  // A range hidden is in one line: the decorations of a plugin may not
  // hide a line break.
  const conceal = (a: number, b: number, deco: Decoration = hide) => {
    if (b > a && doc.lineAt(a).number === doc.lineAt(b).number) hides.push({ from: a, to: b, deco })
  }
  const reveal = (a: number, b: number) => {
    if (b > a) out.push(markDeco.range(a, b))
  }
  const lines = (a: number, b: number) => {
    const out: number[] = []
    for (let n = doc.lineAt(a).number, last = doc.lineAt(b).number; n <= last; n++) out.push(n)
    return out
  }

  syntaxTree(state).iterate({
    from,
    to,
    enter: ref => {
      const name = ref.name
      const node = ref.node
      if (/^ATXHeading[1-6]$/.test(name)) {
        const line = doc.lineAt(ref.from)
        look(line.number).heading = Number(name.slice(-1))
        const shown = caretOn(line)
        for (const m of node.getChildren('HeaderMark')) {
          if (shown) reveal(m.from, m.to)
          else if (m.from === node.from) conceal(m.from, skipSpace(doc, m.to, line.to))
          else {
            let a = m.from
            while (a > line.from && /[ \t]/.test(doc.sliceString(a - 1, a))) a--
            conceal(a, m.to)
          }
        }
        return true
      }
      if (name === 'SetextHeading1' || name === 'SetextHeading2') {
        const ls = lines(ref.from, ref.to)
        const level = name === 'SetextHeading1' ? 1 : 2
        ls.slice(0, -1).forEach(n => (look(n).heading = level))
        if (ls.length > 1) look(ls[ls.length - 1]).setext = true
        return true
      }
      if (name === 'FencedCode' || name === 'CodeBlock') {
        const ls = lines(ref.from, ref.to)
        for (const n of ls) look(n).code = true
        look(ls[0]).codeFirst = true
        look(ls[ls.length - 1]).codeLast = true
        if (name === 'FencedCode') {
          const first = doc.line(ls[0]), last = doc.line(ls[ls.length - 1])
          const marks = node.getChildren('CodeMark')
          const closed = ls.length > 1 && marks.length > 1 && doc.lineAt(marks[marks.length - 1].from).number === last.number
          const fences = closed ? [first, last] : [first]
          if (touches(ref.from, ref.to)) {
            for (const f of fences) reveal(f.from, f.to)
          } else {
            for (const f of fences) {
              look(f.number).fence = true
              conceal(f.from, f.to)
            }
          }
        }
        return false
      }
      if (name === 'Blockquote') {
        const ls = lines(ref.from, ref.to)
        for (const n of ls) look(n).quote++
        if (!node.parent || node.parent.name !== 'Blockquote') {
          look(ls[0]).quoteFirst = true
          look(ls[ls.length - 1]).quoteLast = true
        }
        return true
      }
      if (name === 'QuoteMark') {
        const line = doc.lineAt(ref.from)
        if (caretOn(line)) reveal(ref.from, ref.to)
        else conceal(ref.from, Math.min(ref.to + (/[ \t]/.test(doc.sliceString(ref.to, ref.to + 1)) ? 1 : 0), line.to))
        return false
      }
      if (name === 'HorizontalRule') {
        const line = doc.lineAt(ref.from)
        if (caretOn(line)) reveal(ref.from, ref.to)
        else {
          look(line.number).rule = true
          conceal(ref.from, ref.to)
        }
        return false
      }
      if (name === 'ListItem') {
        const depth = depthOf(node)
        for (const n of lines(ref.from, ref.to)) look(n).list = Math.max(look(n).list, depth)
        const mark = node.getChild('ListMark')
        const line = doc.lineAt(ref.from)
        if (!mark || doc.lineAt(mark.from).number !== line.number) return true
        const l = look(line.number)
        l.item = true
        let start = mark.from
        while (start > line.from && /[ \t]/.test(doc.sliceString(start - 1, start))) start--
        let textStart = skipSpace(doc, mark.to, line.to)
        const task = node.getChild('Task')
        const box = task?.getChild('TaskMarker')
        let checked = false
        if (box && box.from === textStart) {
          textStart = skipSpace(doc, box.to, line.to)
          checked = /x/i.test(doc.sliceString(box.from, box.to))
          if (checked) for (const n of lines(task!.from, task!.to)) look(n).done = true
        }
        const shown = sel.some(r => (r.empty ? r.from >= start && r.from < textStart : r.from < textStart && r.to > start))
        if (shown) {
          reveal(mark.from, textStart)
          return true
        }
        let widget: Marker
        if (box && box.from < textStart) {
          widget = new Marker('task', '', checked, checked ? labels.todoDone : labels.todoOpen)
        } else if (node.parent?.name === 'OrderedList') {
          let index = 0
          for (let s = node.prevSibling; s; s = s.prevSibling) if (s.name === 'ListItem') index++
          const firstItem = node.parent.getChild('ListItem')
          const firstMark = firstItem?.getChild('ListMark')
          const startAt = firstMark ? parseInt(doc.sliceString(firstMark.from, firstMark.to), 10) || 0 : 1
          widget = new Marker('number', ordinal(depth % 3 === 1 ? startAt + index : index + 1, depth), false, '')
        } else {
          widget = new Marker('bullet', bullets[(depth - 1) % 3], false, '')
        }
        conceal(start, textStart, Decoration.replace({ widget }))
        return true
      }
      const inl = inlineClass[name]
      if (inl) {
        const marks = node.getChildren(inl[1])
        if (marks.length < 2) return true
        const open = marks[0], close = marks[marks.length - 1]
        if (close.from > open.to) out.push(inlineDeco[name].range(open.to, close.from))
        if (touches(ref.from, ref.to)) {
          reveal(open.from, open.to)
          reveal(close.from, close.to)
        } else {
          conceal(open.from, open.to)
          conceal(close.from, close.to)
        }
        return name !== 'InlineCode'
      }
      if (name === 'Link') {
        const marks = node.getChildren('LinkMark')
        const url = node.getChild('URL')
        const close = marks.find(m => doc.sliceString(m.from, m.to) === ']')
        const inline = marks.some(m => doc.sliceString(m.from, m.to) === '(')
        const href = url ? doc.sliceString(url.from, url.to).replace(/^<([\s\S]*)>$/, '$1') : ''
        if (!close) return true
        if (close.from > ref.from + 1) {
          out.push(Decoration.mark({ class: 'md-link', attributes: href ? { 'data-href': href } : {} }).range(ref.from + 1, close.from))
        }
        if (touches(ref.from, ref.to) || !inline) {
          reveal(ref.from, ref.from + 1)
          reveal(close.from, ref.to)
        } else {
          conceal(ref.from, ref.from + 1)
          conceal(close.from, ref.to)
        }
        // The text's own formats; not the URL, which is no bare link.
        for (let c = node.firstChild; c; c = c.nextSibling) {
          if (c.from > ref.from && c.to <= close.from) visitInline(c)
        }
        return false
      }
      if (name === 'Autolink') {
        const url = node.getChild('URL')
        if (!url) return false
        out.push(Decoration.mark({ class: 'md-link', attributes: { 'data-href': doc.sliceString(url.from, url.to) } }).range(url.from, url.to))
        if (touches(ref.from, ref.to)) {
          reveal(ref.from, url.from)
          reveal(url.to, ref.to)
        } else {
          conceal(ref.from, url.from)
          conceal(url.to, ref.to)
        }
        return false
      }
      if (name === 'URL') {
        // A bare URL (https://…) takes the link's color.
        out.push(Decoration.mark({ class: 'md-link', attributes: { 'data-href': doc.sliceString(ref.from, ref.to) } }).range(ref.from, ref.to))
        return false
      }
      if (name === 'Image' || name === 'HTMLBlock' || name === 'CommentBlock' || name === 'Table' || name === 'LinkReference') return false
      return true
    },
  })

  // The formats in a link's text, which the walk above leaves.
  function visitInline(n: SyntaxNode) {
    const inl = inlineClass[n.name]
    if (!inl) {
      for (let c = n.firstChild; c; c = c.nextSibling) visitInline(c)
      return
    }
    const marks = n.getChildren(inl[1])
    if (marks.length < 2) return
    const open = marks[0], close = marks[marks.length - 1]
    if (close.from > open.to) out.push(inlineDeco[n.name].range(open.to, close.from))
    if (touches(n.from, n.to)) {
      reveal(open.from, open.to)
      reveal(close.from, close.to)
    } else {
      conceal(open.from, open.to)
      conceal(close.from, close.to)
    }
    if (n.name !== 'InlineCode') for (let c = n.firstChild; c; c = c.nextSibling) visitInline(c)
  }

  // Hidden ranges that meet become one, a widget kept.
  hides.sort((a, b) => a.from - b.from || b.to - a.to)
  let last: { from: number; to: number; deco: Decoration } | null = null
  for (const h of hides) {
    if (last && h.from < last.to) {
      last.to = Math.max(last.to, h.to)
      if (last.deco === hide && h.deco !== hide) last.deco = h.deco
      continue
    }
    if (last) out.push(last.deco.range(last.from, last.to))
    last = { ...h }
  }
  if (last) out.push(last.deco.range(last.from, last.to))

  // The lines' looks.
  const empty = doc.length === 0
  const lastLine = doc.lines
  for (let n = doc.lineAt(from).number, end = doc.lineAt(to).number; n <= end; n++) {
    const line = doc.line(n)
    const l = looks.get(n) ?? { quote: 0, list: 0 }
    const cls: string[] = []
    const style: string[] = []
    if (l.code) {
      cls.push('md-code')
      if (l.codeFirst) cls.push('md-code-first')
      if (l.codeLast) cls.push('md-code-last')
      if (l.fence) cls.push('md-fence')
    } else if (!empty && (blank.test(line.text) || (l.quote > 0 && quoteOnly.test(line.text))) && !(n === lastLine && caretOn(line) && n > 1 && blank.test(line.text))) {
      cls.push('md-blank')
    } else if (l.heading) {
      cls.push('md-h' + Math.min(l.heading, 4))
      if (n === 1) cls.push('md-first')
    } else if (l.setext) {
      cls.push('md-setext')
    }
    if (l.rule) cls.push('md-hr')
    if (l.done) cls.push('md-done')
    if (l.quote > 0) {
      cls.push('md-quote')
      if (l.quote > 1) cls.push('md-quote2')
      if (l.quoteFirst) cls.push('md-quote-first')
      if (l.quoteLast) cls.push('md-quote-last')
    }
    if (l.list > 0 || l.quote > 0) {
      const indent = l.list * 20
      if (l.quote > 0) style.push(`padding-left:calc(var(--z)*${l.quote * 15 + indent}px)`)
      else style.push(`margin-left:calc(var(--z)*${indent}px)`)
      if (l.item) style.push('text-indent:calc(var(--z)*-20px)')
    }
    if (l.item && !l.code && inList(state, n - 1)) cls.push('md-gap')
    if (cls.length || style.length) {
      const attributes: Record<string, string> = {}
      if (cls.length) attributes.class = cls.join(' ')
      if (style.length) attributes.style = style.join(';')
      out.push(Decoration.line({ attributes }).range(line.from))
    }
  }
  return Decoration.set(out, true)
}

// What refresh reads of an update of the view.
export interface PreviewUpdate {
  startState: EditorState
  state: EditorState
  changes: ViewUpdate['changes']
  docChanged: boolean
  viewportChanged: boolean
  selectionSet: boolean
  transactions: readonly { effects: readonly StateEffect<any>[] }[]
}

// refresh is the decorations after an update: while an input method
// composes, the same ones moved with the text (11.9: no mark shown or
// hidden, nothing restyled); else made again (make) when what they show
// changed, the composition's end included.
export function refresh(prev: DecorationSet, u: PreviewUpdate, make: () => DecorationSet): DecorationSet {
  const was = u.startState.field(composing), now = u.state.field(composing)
  if (now) return prev.map(u.changes)
  if (u.docChanged || u.viewportChanged || u.selectionSet || was !== now || syntaxTree(u.startState) !== syntaxTree(u.state) ||
    u.transactions.some(tr => tr.effects.some(e => e.is(relabel)))) {
    return make()
  }
  return prev
}

// The plugin keeps the decorations of what shows.
const preview = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = this.make(view)
    }
    make(view: EditorView) {
      const ranges = view.visibleRanges
      if (!ranges.length) return Decoration.none
      const from = view.state.doc.lineAt(ranges[0].from).from
      const to = view.state.doc.lineAt(ranges[ranges.length - 1].to).to
      return build(view.state, from, to)
    }
    update(u: ViewUpdate) {
      this.decorations = refresh(this.decorations, u, () => this.make(u.view))
    }
  },
  { decorations: v => v.decorations },
)

// livePreview is the live preview, with the composition it waits for.
export function livePreview(): Extension {
  return [composing, composingEvents, preview]
}
