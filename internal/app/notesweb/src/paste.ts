// Paste (design.md 11.9): another app's copy comes in as Markdown, a copy
// of plain text as it is, a URL over a selection links it. Each paste is
// one undo step. htmlToMarkdown is Liubai's paste.ts (MIT, Copyright (c)
// 2026 echoVic) without its images, highlights and HTML marks, which
// notes don't have (design.md 11.11).

import TurndownService from 'turndown'
import { gfm } from 'turndown-plugin-gfm'
import type { EditorState, TransactionSpec } from '@codemirror/state'
import { isolateHistory } from '@codemirror/commands'
import { oneURL, linkSpec } from './commands.ts'

// pasteText puts text in place of the selection, its line breaks the
// note's: one undo step.
export function pasteText(state: EditorState, text: string): TransactionSpec {
  text = text.replace(/\r\n?|\n/g, state.lineBreak)
  return { ...state.replaceSelection(text), userEvent: 'input.paste', annotations: isolateHistory.of('full'), scrollIntoView: true }
}

// pasteSpec is what pasting the clipboard's html (or "") and plain text
// does: a URL alone over a selection links it; HTML that says more than
// its text becomes Markdown; plain text pastes as it is, never as code.
export function pasteSpec(state: EditorState, html: string, plain: string, parse?: Parse): TransactionSpec | null {
  const url = oneURL(plain)
  if (url && !state.selection.main.empty) {
    return { ...linkSpec(state, url), userEvent: 'input.paste', annotations: isolateHistory.of('full') }
  }
  const text = html ? htmlToMarkdown(html, plain, parse) : plain
  if (!text) return null
  return pasteText(state, text)
}

// Parse makes a document of HTML: the page's DOMParser; tests give
// another.
export type Parse = (html: string) => Document

const domParse: Parse = html => new DOMParser().parseFromString(html, 'text/html')

const block = /^(ADDRESS|ARTICLE|ASIDE|BLOCKQUOTE|BODY|DIV|H[1-6]|LI|OL|P|PRE|SECTION|TABLE|TD|TH|UL)$/
const punctuation = /[\p{P}\p{S}]/u
const word = (node: HTMLElement) => node.nodeName === 'P' && /mso-list\s*:/i.test(node.getAttribute('style') || '')
const style = (node: Element, name: string) =>
  (node.getAttribute('style') || '').match(new RegExp('(?:^|;)\\s*' + name + '\\s*:\\s*([^;]+)', 'i'))?.[1].trim().toLowerCase() || ''
// Code editors mark copied code up as CodeMirror's lines or as monospace
// text that keeps its spaces. Chrome inlines the same styles on a page's
// code blocks when it copies the page.
const editorCode = (node: Element) =>
  /\bcm-(?:content|line)\b/.test(node.getAttribute('class') || '') ||
  (/\bpre(?:-wrap)?\b/.test(style(node, 'white-space')) && /monospace|menlo|consolas|courier/i.test(style(node, 'font-family')) &&
    !Array.from(node.getElementsByTagName('*')).some(child => block.test(child.nodeName)))
// The text of code, with its <br> and the ends of its lines (an empty line
// holds a <br>) as line breaks, and indentation in plain spaces.
const codeText = (node: Node): string =>
  node.nodeType === 3
    ? (node.nodeValue || '').replace(/\u00a0/g, ' ')
    : node.nodeName === 'BR'
      ? '\n'
      : Array.from(node.childNodes).map(child => {
        const text = codeText(child)
        return block.test(child.nodeName) && !text.endsWith('\n') ? text + '\n' : text
      }).join('')

function formats(node: HTMLElement): string[] {
  const weight = style(node, 'font-weight'), result: string[] = []
  if ((['B', 'STRONG'].includes(node.nodeName) && (!weight || weight === 'bolder')) || weight === 'bold' || Number.parseInt(weight, 10) >= 600) result.push('**')
  if (['I', 'EM'].includes(node.nodeName) || style(node, 'font-style') === 'italic') result.push('*')
  if (['S', 'STRIKE', 'DEL'].includes(node.nodeName) || /\bline-through\b/.test(style(node, 'text-decoration') + ' ' + style(node, 'text-decoration-line'))) result.push('~~')
  return result
}

function neighbour(node: Node, direction: 'previousSibling' | 'nextSibling'): string {
  for (let current: Node | null = node; current && !block.test(current.nodeName); current = current.parentNode) {
    for (let sibling = current[direction]; sibling; sibling = sibling[direction]) {
      if (block.test(sibling.nodeName)) return ''
      const text = sibling.textContent || ''
      if (text) return direction === 'previousSibling' ? Array.from(text).at(-1)! : Array.from(text)[0]
    }
  }
  return ''
}

function emphasis(content: string, node: HTMLElement, marker: string): string {
  for (let parent = node.parentElement; parent && !block.test(parent.nodeName); parent = parent.parentElement) {
    if (formats(parent).includes(marker)) return content
  }
  const continues = (sibling: Node | null) => sibling?.nodeType === 1 && formats(sibling as HTMLElement).join(',') === formats(node).join(',')
  const opening = continues(node.previousSibling) ? '' : marker, closing = continues(node.nextSibling) ? '' : marker
  let before = '', after = ''
  const crowded = (text: string) => !!text && !/[\s\p{P}\p{S}]/u.test(text)
  const movable = (token: string) => punctuation.test(token) && (token.length > 1 || !/[*_~`\\]/.test(token))
  if (opening && crowded(neighbour(node, 'previousSibling'))) {
    while (content) {
      const token = content.match(/^\\[\p{P}\p{S}]/u)?.[0] || Array.from(content)[0]
      if (!movable(token)) break
      before += token
      content = content.slice(token.length)
    }
  }
  if (closing && crowded(neighbour(node, 'nextSibling'))) {
    while (content) {
      const token = content.match(/\\[\p{P}\p{S}]$/u)?.[0] || Array.from(content).at(-1)!
      if (!movable(token)) break
      after = token + after
      content = content.slice(0, -token.length)
    }
  }
  return before + (content ? opening + content + closing : '') + after
}

function ordinal(marker: string): number {
  if (/^\d/.test(marker)) return Number.parseInt(marker, 10)
  const letters = marker.replace(/[.)]/g, '').toLowerCase()
  if (/^[ivxlcdm]+$/.test(letters)) {
    const values: Record<string, number> = { i: 1, v: 5, x: 10, l: 50, c: 100, d: 500, m: 1000 }
    let result = 0, last = 0
    for (const char of Array.from(letters).reverse()) {
      const value = values[char]
      result += value < last ? -value : value
      last = value
    }
    return result
  }
  return letters.charCodeAt(0) - 96
}

// htmlToMarkdown is the Markdown of a copy's HTML, or its plain text when
// that says the same (a copy of plain lines from a web page) or the copy
// is code alone.
export function htmlToMarkdown(html: string, plain: string, parse: Parse = domParse): string {
  const body = parse(html).body, code: Element[] = []
  // Cocoa's writer appends empty <b> siblings. They must not count as
  // continuing emphasis.
  for (const el of [...body.querySelectorAll('b,strong,i,em,s,strike,del,span')].reverse()) {
    if (!el.textContent && !el.children.length) el.remove()
  }
  // A <pre> is code already: it is taken whole when code is styled inside it.
  ;(function find(node: Element) {
    for (const child of Array.from(node.children)) {
      if (editorCode(child) || (child.nodeName === 'PRE' && Array.from(child.getElementsByTagName('*')).some(editorCode))) code.push(child)
      else if (child.nodeName !== 'PRE') find(child)
    }
  })(body)
  // Code that is all that was copied pastes as its text. Among other
  // content it becomes inline code or a code block, whose <pre> keeps its
  // spaces from turndown.
  const squash = (text: string) => text.replace(/\s+/g, '')
  if (code.length && squash(code.map(node => node.textContent || '').join('')) === squash(plain)) return plain
  for (const node of code) {
    const text = codeText(node).replace(/\n$/, '')
    const language = ((node.querySelector('code')?.getAttribute('class') || '') + ' ' + (node.getAttribute('class') || '')).match(/\b(?:language|lang)-([\w+-]+)/)?.[1]
    const inline = (!block.test(node.nodeName) || /^T[DH]$/.test(node.nodeName)) && !text.includes('\n'), doc = body.ownerDocument
    const replacement = doc.createElement(inline ? 'code' : 'pre'), inner = inline ? replacement : replacement.appendChild(doc.createElement('code'))
    if (language) inner.className = 'language-' + language
    inner.textContent = text
    // A <pre> or <code> gives way to the code; other elements, such as
    // table cells, hold it.
    if (/^(PRE|CODE)$/.test(node.nodeName)) node.parentNode!.replaceChild(replacement, node)
    else {
      node.textContent = ''
      node.appendChild(replacement)
    }
  }
  const service = new TurndownService({ headingStyle: 'atx', codeBlockStyle: 'fenced', bulletListMarker: '-', emDelimiter: '*', strongDelimiter: '**', linkStyle: 'inlined' })
  service.use(gfm)
  service.addRule('table', {
    filter: 'table',
    replacement: (content, input) => {
      const table = input as HTMLTableElement
      if (!table.rows.length) return ''
      const rows = content.trim().replace(/\n{2,}/g, '\n').split('\n')
      if (!/^\|[ :|-]+\|$/.test(rows[1] || '')) {
        rows.splice(1, 0, '| ' + Array.from(table.rows[0].cells).map(cell => ({ left: ':--', right: '--:', center: ':-:' } as Record<string, string>)[cell.getAttribute('align') || ''] || '---').join(' | ') + ' |')
      }
      return '\n\n' + rows.join('\n') + '\n\n'
    },
  })
  // As turndown-plugin-gfm's cell, with the cell's own pipes escaped and
  // its line breaks kept inside the row.
  service.addRule('tableCell', {
    filter: ['th', 'td'],
    replacement: (content, node) =>
      (Array.prototype.indexOf.call(node.parentNode!.childNodes, node) ? ' ' : '| ') +
      content.trim().replace(/[ \t]*\n+[ \t]*/g, '<br>').replace(/(\\*)\|/g, (pipe, slashes: string) => slashes.length % 2 ? pipe : slashes + '\\|') + ' |',
  })
  service.addRule('tableParagraph', {
    filter: node => node.nodeName === 'P' && !!(node as HTMLElement).closest('td,th'),
    replacement: (content, node) => content.trim().replace(/\n+/g, '<br>') + ((node as HTMLElement).nextElementSibling ? '<br>' : ''),
  })
  service.addRule('listItem', {
    filter: 'li',
    replacement: (content, node) => {
      const parent = node.parentNode as HTMLElement
      const prefix = parent.nodeName === 'OL' ? String(Number(parent.getAttribute('start') || 1) + Array.from(parent.children).indexOf(node as HTMLElement)) + '. ' : '- '
      // The checkbox rule adds a space before the item's own.
      return prefix + content.replace(/^\n+/, '').replace(/^(\[[ x]\]) +/, '$1 ').replace(/\n+$/, '\n').replace(/\n/g, '\n    ') + (node.nextSibling ? '\n' : '')
    },
  })
  service.addRule('wordList', {
    filter: word,
    replacement: (content, input) => {
      const node = input as HTMLElement
      const marker = Array.from(node.getElementsByTagName('span')).find(span => style(span, 'mso-list') === 'ignore')?.textContent?.trim() || ''
      const level = Number((node.getAttribute('style') || '').match(/\blevel(\d+)/i)?.[1] || 1)
      const prefix = /^(\d+|[a-z]+)[.)]$/i.test(marker) ? ordinal(marker) + '. ' : '- '
      return '\n' + '    '.repeat(Math.max(0, Math.min(level - 1, 20))) + prefix + content.trim() + '\n'
    },
  })
  service.addRule('wordMarker', { filter: node => style(node, 'mso-list') === 'ignore', replacement: () => '' })
  service.addRule('styledEmphasis', {
    filter: node => style(node, 'mso-list') !== 'ignore' && (['B', 'STRONG', 'I', 'EM', 'S', 'STRIKE', 'DEL'].includes(node.nodeName) || node.nodeName === 'SPAN'),
    replacement: (content, input) => {
      const node = input as HTMLElement
      for (const marker of formats(node)) content = emphasis(content, node, marker)
      return content
    },
  })
  service.addRule('fencedLanguage', {
    filter: node => node.nodeName === 'PRE' && node.firstChild?.nodeName === 'CODE',
    replacement: (_content, input) => {
      const node = input as HTMLElement
      const codeEl = node.firstChild as HTMLElement
      const language = (codeEl.getAttribute('class') || node.getAttribute('class') || '').match(/\b(?:language|lang)-([\w+-]+)/)?.[1] || ''
      // The whole <pre>: its lines may be in several <code> elements.
      const text = (node.textContent || '').replace(/\n$/, '')
      const fence = '`'.repeat(Math.max(3, ...(text.match(/`+/g) || []).map(run => run.length + 1)))
      return '\n\n' + fence + language + '\n' + text + '\n' + fence + '\n\n'
    },
  })
  // Images are not shown in notes (design.md 11.11): their text stays.
  service.addRule('image', { filter: 'img', replacement: (_content, input) => ((input as HTMLElement).getAttribute('alt') || '').replace(/[\\[\]]/g, '\\$&') })
  service.remove(node => ['HEAD', 'META', 'STYLE', 'SCRIPT', 'TITLE', 'O:P'].includes(node.nodeName))
  const markdown = service.turndown(body as unknown as HTMLElement)
  const unescaped = markdown.replace(/\\([!-/:-@[-`{-~])/g, '$1')
  const comparable = (text: string) => text.replace(/\r\n?/g, '\n').replace(/[ \t]+\n/g, '\n').replace(/\n+/g, '\n').trim()
  return comparable(unescaped) === comparable(plain) ? plain : markdown
}
