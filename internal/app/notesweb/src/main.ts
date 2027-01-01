// The notes window's editing area (design.md 11.13): CodeMirror 6 over a
// note's Markdown, the page in a web view of Gocast's notes window. Gocast
// tells the page which note shows, its look and what to find; the page
// tells Gocast the text as it changes, the headings and where the text is
// scrolled. The text Gocast writes to the file is the editor's, byte for
// byte.

import { EditorView, type ViewUpdate } from '@codemirror/view'
import { EditorSelection, type EditorState } from '@codemirror/state'
import { call, on } from './bridge.ts'
import { noteText } from './markdown.ts'
import { noteEditorState, formatKeys, host, placeholderText, contentLabel } from './editor.ts'
import { placeholder } from '@codemirror/view'
import { composing, labels, relabel, hooks, settle } from './preview.ts'
import { setFound, findIn } from './find.ts'
import { pasteSpec, pasteText } from './paste.ts'
import { tickAt } from './commands.ts'
import { headings, current, jump, type Head } from './toc.ts'
import { codeCopy, copyLabels } from './codecopy.ts'
import { replaceText, placeIn } from './replace.ts'
import { followBars } from './bars.ts'
import { aboveFoot, clear, look, setFoot } from './foot.ts'

// --- What Gocast says ---

interface Show {
  key: number // the note's, for this run: its own undo, selection and scroll
  base: number // the version of the text, Gocast's: one more as it reads the file again
  text: string
  focus: boolean
}

interface Offer {
  key: number
  seq: number // the last edit of the note that came to Gocast, 0 for none
  base: number // what the text's base will be
  text: string
}

interface Style {
  dark: boolean
  zoom: number // 1 for 100%
  foot: number // the room under the text for Gocast's capsule over it, in px; 0 for none
  vars: Record<string, string> // CSS variables: colors
  placeholder: string
  editor: string // the editor's name to a screen reader
  todoDone: string
  todoOpen: string
  copy: string
  copied: string
}

interface Find {
  key: number
  query: string // "" for none: the marks go
  current: number // the match shown
  scroll: boolean // scrolled to it
  select: boolean // find ends: the match shown selected, the caret in the text
}

// --- The editor ---

const keys = formatKeys((view, text) => view.dispatch(pasteText(view.state, text)))

host.clipboard = async () => ((await call('Clipboard')) as string) || ''
host.ticked = checked => void call('Ticked', checked)

let style: Style | null = null
let curKey = -1
let base = 0 // of the note showing: its edits are of it
const kept = new Map<number, { state: EditorState; scroll: number; base: number }>()
const sent = new Map<number, string>() // the text Gocast has, by note
const told = new Map<number, number>() // the last edit sent, by note
let seq = 0
let typedSinceMove = false
let copier: ReturnType<typeof codeCopy> | null = null

// looks are the effects that give a state the labels of the moment.
function looks() {
  return [
    placeholderText.reconfigure(placeholder(style?.placeholder ?? '')),
    contentLabel.reconfigure(EditorView.contentAttributes.of({ 'aria-label': style?.editor ?? '' })),
    relabel.of(null),
  ]
}

// The page's own part of every note's state: what it tells Gocast, and
// the events it takes before the editor.
const extra = [
  aboveFoot,
  EditorView.updateListener.of(u => {
    if (u.docChanged || (u.startState.field(composing) && !u.state.field(composing))) tell(u)
    if (u.docChanged) copier?.update()
    if (u.docChanged && finding && !u.state.field(composing)) refindSoon()
    if (u.docChanged || u.selectionSet || u.geometryChanged || u.viewportChanged || u.heightChanged) reportSoon()
  }),
  EditorView.domEventHandlers({
    paste(e, v) {
      if (v.composing || v.state.field(composing)) return false
      const data = e.clipboardData
      if (!data) return false
      e.preventDefault()
      const spec = pasteSpec(v.state, data.getData('text/html'), data.getData('text/plain'))
      if (spec) v.dispatch(spec)
      return true
    },
    mousedown(e) {
      const a = (e.target as HTMLElement).closest?.('[data-href]') as HTMLElement | null
      if (a && e.metaKey && e.button === 0) {
        // ⌘-click opens the link in the default browser; the caret stays.
        e.preventDefault()
        call('OpenLink', a.dataset.href)
        return true
      }
      return false
    },
    drop(e) {
      // Files dropped are not the note's text, nor a page to go to.
      if (e.dataTransfer?.types.includes('Files')) {
        e.preventDefault()
        return true
      }
      return false
    },
  }),
]

const newState = (text: string) => noteEditorState(text, keys, extra)

const parent = document.getElementById('editor')!

const view: EditorView = new EditorView({
  parent,
  state: newState(''),
  dispatchTransactions(trs, view) {
    view.update(trs)
  },
})

hooks.tick = (v, pos) => {
  const r = tickAt(v.state, pos)
  if (r) v.dispatch(r.spec)
}

// --- Telling Gocast ---

// tell sends the text once it changed and no input method composes (11.9:
// no save while composing).
function tell(u: ViewUpdate) {
  push(u.state, u.transactions.some(tr => tr.isUserEvent('input') || tr.isUserEvent('delete')))
}

// push sends Gocast the text of the note showing, of state, if it is not
// the one it has; typed when a key typed it.
function push(state: EditorState, typed: boolean) {
  if (curKey < 0 || state.field(composing)) return
  const text = noteText(state)
  if (sent.get(curKey) === text) return
  sent.set(curKey, text)
  if (typed) typedSinceMove = true
  told.set(curKey, ++seq)
  call('Edited', curKey, seq, base, text, typed)
}

let heads: Head[] = []
let headsOf: EditorState['doc'] | null = null
let reported = ''

// report tells Gocast the headings, the current one and whether the text
// is scrolled, when they changed.
function report() {
  if (curKey < 0 || view.state.field(composing)) return
  if (headsOf !== view.state.doc) {
    heads = headings(view.state)
    headsOf = view.state.doc
  }
  const r = {
    key: curKey,
    heads: heads.map(h => ({ level: h.level, text: h.text })),
    current: current(view, heads),
    scrolled: view.scrollDOM.scrollTop > 0.5,
    selected: selectedLine(view.state),
  }
  const s = JSON.stringify(r)
  if (s === reported) return
  reported = s
  call('Report', r)
}

// selectedLine is the text selected when it is on one line, for ⌘F to
// look for; "" else.
function selectedLine(state: EditorState): string {
  const { from, to } = state.selection.main
  if (from === to || to - from > 1000) return ''
  const s = state.sliceDoc(from, to)
  return s.includes('\n') ? '' : s
}

let reportWait = 0
function reportSoon() {
  if (reportWait) return
  reportWait = requestAnimationFrame(() => {
    reportWait = 0
    view.requestMeasure({
      read: () => {
        look(view)
        report()
      },
    })
  })
}

copier = codeCopy(view, text => void call('Copy', text))

view.scrollDOM.addEventListener('scroll', reportSoon, { passive: true })
followBars()

let refindWait = 0
function refindSoon() {
  if (refindWait) return
  refindWait = requestAnimationFrame(() => {
    refindWait = 0
    if (finding) find({ ...finding, scroll: false })
  })
}

// --- Showing a note ---

function show(s: Show) {
  // What the last note had over its text goes, before the new text is
  // measured: it may be shorter.
  copier?.reset()
  view.scrollDOM.querySelectorAll('.md-flash').forEach(f => f.remove())
  if (curKey >= 0) kept.set(curKey, { state: view.state, scroll: view.scrollDOM.scrollTop, base })
  const was = kept.get(s.key)
  let scroll = -1
  // The note's state kept, unless Gocast read its file again since (the
  // base another) and the text is not the same: of the same base, the
  // page's text is the newer, its last edit maybe not come to Gocast yet.
  if (was && (was.base === s.base || noteText(was.state) === s.text)) {
    view.setState(was.state)
    scroll = was.scroll
  } else {
    view.setState(newState(s.text))
  }
  curKey = s.key
  base = s.base
  finding = null
  foundOf = null
  sent.set(s.key, s.text)
  // A note kept loses the marks of a find in it; Gocast finds anew. One
  // left as an input method composed in it is composed no more.
  view.dispatch({ effects: [...looks(), setFound.of({ ranges: [], current: -1 }), ...settle(view.state, view.composing)] })
  push(view.state, false)
  if (scroll >= 0) {
    view.requestMeasure({
      read: () => {},
      write: () => {
        view.scrollDOM.scrollTop = scroll
        look(view)
        clear(view)
      },
    })
  } else {
    view.dispatch({ effects: EditorView.scrollIntoView(view.state.selection.main.head, { y: 'nearest' }) })
  }
  headsOf = null
  reported = ''
  reportSoon()
  if (s.focus) view.focus()
}

// offer puts a text changed elsewhere in place of a note's, unless there
// is something of it here that Gocast does not know: an edit on its way,
// or what an input method composes, which nothing may move. It tells
// Gocast which.
function offer(o: Offer) {
  const was = kept.get(o.key)
  const state = o.key === curKey ? view.state : was?.state
  if (state && ((told.get(o.key) ?? 0) !== o.seq || state.field(composing) || (o.key === curKey && view.composing))) {
    call('Took', o.key, o.base, false)
    return
  }
  if (state) sent.set(o.key, o.text)
  if (o.key === curKey) {
    base = o.base
    if (noteText(state!) !== o.text) replaceShown(o.text)
  } else if (was) {
    // Shown again, it is laid out anew: the first line it showed is not
    // worth keeping.
    const spec = replaceText(was.state, o.text)
    kept.set(o.key, { state: spec ? was.state.update(spec).state : anew(was.state, o.text), scroll: was.scroll, base: o.base })
  }
  call('Took', o.key, o.base, true)
}

// anew is a state of text, the caret where it was in state.
function anew(state: EditorState, text: string): EditorState {
  const s = newState(text)
  return s.update({ selection: { anchor: placeIn(state, s) } }).state
}

// replaceShown makes the text showing text, the first line in sight
// staying where it is.
function replaceShown(text: string) {
  const top = view.scrollSnapshot()
  const spec = replaceText(view.state, text)
  if (spec) {
    const changes = view.state.changes(spec.changes)
    view.dispatch({ ...spec, changes, effects: top.map(changes) ?? [] })
  }
  if (noteText(view.state) !== text) {
    view.setState(anew(view.state, text))
    view.dispatch({ effects: looks() })
  }
  copier?.update()
}

function applyStyle(s: Style) {
  style = s
  const root = document.documentElement.style
  root.setProperty('--z', String(s.zoom))
  for (const [k, v] of Object.entries(s.vars)) root.setProperty('--' + k, v)
  root.setProperty('color-scheme', s.dark ? 'dark' : 'light')
  labels.todoDone = s.todoDone
  labels.todoOpen = s.todoOpen
  copyLabels.copy = s.copy
  copyLabels.copied = s.copied
  copier?.relabel()
  view.dispatch({ effects: looks() })
  view.requestMeasure()
  setFoot(view, s.foot || 0)
  reportSoon()
}

on<Show>('notes.show', show)
on<Offer>('notes.offer', offer)
on<Style>('notes.style', applyStyle)
// find finds what Gocast's bar looks for, marks it, and says how often.
// The matches are found again as the text changes while the bar is open.
let finding: Find | null = null
let foundOf: { doc: EditorState['doc']; query: string; ranges: [number, number][] } | null = null

function find(f: Find) {
  if (f.key !== curKey) return
  if (!f.query) {
    finding = null
    foundOf = null
    view.dispatch({ effects: setFound.of({ ranges: [], current: -1 }) })
    return
  }
  if (f.select) {
    const r = matches(f.query)[f.current]
    finding = null
    foundOf = null
    view.dispatch({
      effects: setFound.of({ ranges: [], current: -1 }),
      ...(r ? { selection: EditorSelection.single(r[0], r[1]), scrollIntoView: true } : {}),
    })
    view.focus()
    return
  }
  finding = f
  const ranges = matches(f.query)
  const current = ranges.length ? Math.min(Math.max(f.current, 0), ranges.length - 1) : -1
  const effects: any[] = [setFound.of({ ranges, current })]
  const cur = ranges[current]
  if (f.scroll && cur && !view.state.field(composing)) effects.push(EditorView.scrollIntoView(cur[0], { y: 'center' }))
  view.dispatch({ effects })
  call('Found', f.key, f.query, ranges.length, current)
}

function matches(query: string): [number, number][] {
  if (!foundOf || foundOf.doc !== view.state.doc || foundOf.query !== query) {
    foundOf = { doc: view.state.doc, query, ranges: findIn(view.state.doc.toString(), query) }
  }
  return foundOf.ranges
}

on<Find>('notes.find', find)
on<{ index: number }>('notes.jump', j => {
  if (headsOf !== view.state.doc) {
    heads = headings(view.state)
    headsOf = view.state.doc
  }
  const h = heads[j.index]
  if (h) jump(view, h)
})
on<{ key: number }>('notes.focus', f => {
  if (f.key === curKey) view.focus()
})
on<{ key: number }>('notes.forget', f => {
  kept.delete(f.key)
  sent.delete(f.key)
  told.delete(f.key)
})

// --- The page never goes anywhere (11.13) ---

// Formats WebKit would apply to the editable text (⌘U and the like):
// the text is Markdown, not HTML.
view.contentDOM.addEventListener('beforeinput', e => {
  if (e.inputType.startsWith('format')) e.preventDefault()
}, true)

for (const type of ['dragover', 'drop']) {
  window.addEventListener(type, e => {
    const files = (e as DragEvent).dataTransfer?.types.includes('Files')
    if (files) {
      e.preventDefault()
      e.stopPropagation()
    }
  }, true)
}
document.addEventListener('click', e => {
  if ((e.target as HTMLElement).closest?.('a[href]')) e.preventDefault()
}, true)
document.addEventListener('contextmenu', e => {
  // Gocast keeps cut, copy and paste in the menu; nothing else of the page.
  if (!(e.target as HTMLElement).closest?.('.cm-editor')) e.preventDefault()
})

// The pointer moving after typing brings the contents back (11.4a).
window.addEventListener('mousemove', () => {
  if (typedSinceMove) {
    typedSinceMove = false
    call('PointerMoved')
  }
}, { passive: true })

window.addEventListener('resize', () => {
  clear(view) // the caret's line as it was, in sight or not
  reportSoon()
})

// What Gocast evaluates in the page: now, the text of the note showing
// as it is, as an edit, as Gocast quits (an edit may be on its way, an
// input method composing); and for the tests of the real window (the e2e
// build drives the page), the view.
;(globalThis as any).notesEditor = {
  now() {
    if (curKey < 0) return null
    const text = noteText(view.state)
    sent.set(curKey, text)
    told.set(curKey, ++seq)
    return { key: curKey, seq, base, text }
  },
  view,
  text: () => noteText(view.state),
  heads: () => headings(view.state),
}

call('Ready')
