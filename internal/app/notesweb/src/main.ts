// The notes window's editing area (design.md 11.13): CodeMirror 6 over a
// note's Markdown, the page in a web view of Gocast's notes window. Gocast
// tells the page which note shows, its look and what find found; the page
// tells Gocast the text as it changes, the headings and where the text is
// scrolled. The text Gocast writes to the file is the editor's, byte for
// byte.

import { EditorView, type ViewUpdate } from '@codemirror/view'
import { EditorSelection, type EditorState } from '@codemirror/state'
import { call, on } from './bridge.ts'
import { noteText } from './markdown.ts'
import { noteEditorState, formatKeys, host, placeholderText, contentLabel } from './editor.ts'
import { placeholder } from '@codemirror/view'
import { composing, labels, relabel, hooks } from './preview.ts'
import { setFound } from './find.ts'
import { pasteSpec, pasteText } from './paste.ts'
import { tickAt } from './commands.ts'
import { headings, current, jump, type Head } from './toc.ts'
import { codeCopy, copyLabels } from './codecopy.ts'

// --- What Gocast says ---

interface Show {
  key: number // the note's, for this run: its own undo, selection and scroll
  text: string
  focus: boolean
}

interface Style {
  dark: boolean
  zoom: number // 1 for 100%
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
  ranges: [number, number][]
  current: number
  scroll: boolean
}

// --- The editor ---

const keys = formatKeys((view, text) => view.dispatch(pasteText(view.state, text)))

host.clipboard = async () => ((await call('Clipboard')) as string) || ''
host.ticked = checked => void call('Ticked', checked)

let style: Style | null = null
let curKey = -1
const kept = new Map<number, { state: EditorState; scroll: number }>()
const sent = new Map<number, string>() // the text Gocast has, by note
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
  EditorView.updateListener.of(u => {
    if (u.docChanged || (u.startState.field(composing) && !u.state.field(composing))) tell(u)
    if (u.docChanged) copier?.update()
    if (u.docChanged || u.geometryChanged || u.viewportChanged || u.heightChanged) reportSoon()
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
  if (curKey < 0 || u.state.field(composing)) return
  const text = noteText(u.state)
  if (sent.get(curKey) === text) return
  sent.set(curKey, text)
  const typed = u.transactions.some(tr => tr.isUserEvent('input') || tr.isUserEvent('delete'))
  if (typed) typedSinceMove = true
  call('Edited', curKey, ++seq, text, typed)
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
  }
  const s = JSON.stringify(r)
  if (s === reported) return
  reported = s
  call('Report', r)
}

let reportWait = 0
function reportSoon() {
  if (reportWait) return
  reportWait = requestAnimationFrame(() => {
    reportWait = 0
    view.requestMeasure({ read: () => report() })
  })
}

copier = codeCopy(view, text => void call('Copy', text))

view.scrollDOM.addEventListener('scroll', reportSoon, { passive: true })

// --- Showing a note ---

function show(s: Show) {
  if (curKey >= 0) kept.set(curKey, { state: view.state, scroll: view.scrollDOM.scrollTop })
  const was = kept.get(s.key)
  let scroll = -1
  if (was && noteText(was.state) === s.text) {
    view.setState(was.state)
    scroll = was.scroll
  } else {
    view.setState(newState(s.text))
  }
  curKey = s.key
  sent.set(s.key, s.text)
  view.dispatch({ effects: looks() })
  if (scroll >= 0) {
    view.requestMeasure({ read: () => {}, write: () => (view.scrollDOM.scrollTop = scroll) })
  } else {
    view.dispatch({ effects: EditorView.scrollIntoView(view.state.selection.main.head, { y: 'nearest' }) })
  }
  headsOf = null
  reported = ''
  reportSoon()
  if (s.focus) view.focus()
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
  reportSoon()
}

on<Show>('notes.show', show)
on<Style>('notes.style', applyStyle)
on<Find>('notes.find', f => {
  if (f.key !== curKey) return
  const len = view.state.doc.length
  const ranges = f.ranges.filter(([a, b]) => a >= 0 && b <= len && b > a)
  const effects: any[] = [setFound.of({ ranges, current: f.current })]
  const cur = f.ranges[f.current]
  if (f.scroll && cur && !view.state.field(composing)) effects.push(EditorView.scrollIntoView(cur[0], { y: 'center' }))
  view.dispatch({ effects })
})
on<{ key: number; anchor: number; head: number }>('notes.select', s => {
  if (s.key !== curKey) return
  const len = view.state.doc.length
  view.dispatch({ selection: EditorSelection.single(Math.min(s.anchor, len), Math.min(s.head, len)), scrollIntoView: true })
  view.focus()
})
on<{ index: number }>('notes.jump', j => {
  if (headsOf !== view.state.doc) {
    heads = headings(view.state)
    headsOf = view.state.doc
  }
  const h = heads[j.index]
  if (h) jump(view, h)
})
on<null>('notes.focus', () => view.focus())
on<{ key: number }>('notes.forget', f => {
  kept.delete(f.key)
  sent.delete(f.key)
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

window.addEventListener('resize', reportSoon)

// For the tests of the real window (the e2e build drives the page).
;(globalThis as any).notesEditor = {
  view,
  text: () => noteText(view.state),
  heads: () => headings(view.state),
}

call('Ready')
