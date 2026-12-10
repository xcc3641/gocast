// The copy button of a block of code (design.md 11.4, copy.md 16.9a): with
// the pointer over a block with code in it, a button at its top right
// copies the code, without its fences; a check for 1.5 s says it did.
// Typing hides it until the pointer moves again.

import type { EditorView } from '@codemirror/view'
import type { SyntaxNode } from '@lezer/common'
import { fullTree, ancestor } from './markdown.ts'

// The icons fill the button as the system's doc.on.doc at 12 does
// (design.md 11.13): two sheets 11 × 13, a line of 1.2; the check 11 × 9,
// a line of 1.8; each centered in the 24 × 24 button.
const copySVG =
  '<svg width="11" height="13" viewBox="0 0 11 13" aria-hidden="true"><rect x="3.6" y="3.6" width="6.8" height="8.8" rx="1.6" fill="none" stroke="currentColor" stroke-width="1.2"/><path d="M0.6 9.4V2.4c0-1 .8-1.8 1.8-1.8h5.4" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>'
const checkSVG =
  '<svg width="11" height="9" viewBox="0 0 11 9" aria-hidden="true"><path d="M0.9 4.7l3.1 3.4 6.1-7.2" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>'

export const copyLabels = { copy: 'Copy Code', copied: 'Copied' }

// codeOf is the code of a block: its lines but the fences and the
// language; an indented block's lines without their indent.
export function codeOf(view: EditorView, block: SyntaxNode): string {
  const { state } = view
  const doc = state.doc
  if (block.name === 'FencedCode') {
    const text = block.getChildren('CodeText')
    if (!text.length) return ''
    return state.sliceDoc(text[0].from, text[text.length - 1].to)
  }
  const first = doc.lineAt(block.from).number, last = doc.lineAt(block.to).number
  const lines: string[] = []
  for (let n = first; n <= last; n++) lines.push(doc.line(n).text.replace(/^(?: {1,4}|\t)/, ''))
  return lines.join(state.lineBreak)
}

// codeCopy puts the button in view's scroller; copy writes the code to
// the clipboard.
export function codeCopy(view: EditorView, copy: (text: string) => void) {
  const host = view.scrollDOM
  const button = document.createElement('button')
  button.className = 'md-copy'
  button.type = 'button'
  button.tabIndex = -1
  button.innerHTML = copySVG
  button.setAttribute('aria-label', copyLabels.copy)
  button.title = copyLabels.copy
  host.appendChild(button)

  let block: SyntaxNode | null = null
  let copied = 0 // the timer of the check, 0 for none

  const place = () => {
    if (!block) return
    const from = view.state.doc.lineAt(block.from).from
    const line = view.lineBlockAt(from)
    const content = view.contentDOM.getBoundingClientRect()
    const box = host.getBoundingClientRect()
    button.style.top = line.top + view.documentTop - box.top + host.scrollTop + 6 + 'px'
    button.style.left = content.right - box.left + host.scrollLeft - 6 - 24 + 'px'
  }
  // park puts the button hidden at the top: anywhere lower it would
  // stretch the scroller of a shorter note.
  let parking = 0
  const park = () => {
    clearTimeout(parking)
    parking = window.setTimeout(() => {
      if (!block) button.style.top = '0px'
    }, 200) // after it faded out
  }
  const hide = () => {
    if (copied) return
    button.classList.remove('md-show')
    block = null
    park()
  }
  const show = (b: SyntaxNode) => {
    block = b
    place()
    button.classList.add('md-show')
  }

  host.addEventListener('mousemove', e => {
    if (e.target === button || button.contains(e.target as Node)) return
    const pos = view.posAtCoords({ x: e.clientX, y: e.clientY })
    if (pos == null) return hide()
    // Over a line of code, and inside the text's width.
    const content = view.contentDOM.getBoundingClientRect()
    if (e.clientX < content.left || e.clientX > content.right) return hide()
    const tree = fullTree(view.state, pos)
    const b = ancestor(tree.resolveInner(pos, 1), 'FencedCode') ?? ancestor(tree.resolveInner(pos, 1), 'CodeBlock') ??
      ancestor(tree.resolveInner(pos, -1), 'FencedCode') ?? ancestor(tree.resolveInner(pos, -1), 'CodeBlock')
    if (!b || !codeOf(view, b)) return hide()
    if (copied && block && b.from !== block.from) return
    show(b)
  })
  host.addEventListener('mouseleave', hide)
  // Typing hides it at once, until the pointer moves.
  view.contentDOM.addEventListener('keydown', () => {
    if (!copied) {
      button.classList.add('md-now')
      hide()
      requestAnimationFrame(() => button.classList.remove('md-now'))
    }
  })
  host.addEventListener('scroll', () => place())
  // The caret stays where it is.
  button.addEventListener('mousedown', e => e.preventDefault())
  button.addEventListener('click', e => {
    e.preventDefault()
    if (!block) return
    copy(codeOf(view, block))
    button.innerHTML = checkSVG
    button.classList.add('md-copied')
    button.setAttribute('aria-label', copyLabels.copied)
    button.title = copyLabels.copied
    clearTimeout(copied)
    copied = window.setTimeout(() => {
      copied = 0
      button.innerHTML = copySVG
      button.classList.remove('md-copied')
      button.setAttribute('aria-label', copyLabels.copy)
      button.title = copyLabels.copy
      if (!button.matches(':hover')) hide()
    }, 1500)
  })
  return {
    relabel() {
      const label = copied ? copyLabels.copied : copyLabels.copy
      button.setAttribute('aria-label', label)
      button.title = label
    },
    update() {
      if (block) {
        // The text changed: the block is found again as the pointer moves.
        hide()
      }
    },
    // reset forgets the block, as another note shows.
    reset() {
      clearTimeout(copied)
      copied = 0
      button.innerHTML = copySVG
      button.classList.remove('md-copied', 'md-show')
      button.setAttribute('aria-label', copyLabels.copy)
      button.title = copyLabels.copy
      block = null
      button.style.top = '0px'
    },
  }
}
