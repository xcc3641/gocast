// turndown-plugin-gfm ships no types: what paste.ts uses of it.
declare module 'turndown-plugin-gfm' {
  import type TurndownService from 'turndown'
  export const gfm: TurndownService.Plugin
}
