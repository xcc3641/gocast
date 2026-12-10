// The page's line to Gocast: calls to the NotesPage service Go binds
// (internal/app/notepage.go) and the events Go emits to the page. Outside
// Gocast (a test, a browser) there is no window.mygo: calls do nothing and
// no event comes.

interface Mygo {
  call(method: string, ...args: unknown[]): Promise<unknown>
  on(event: string, fn: (payload: any) => void): () => void
}

function mygo(): Mygo | undefined {
  return (globalThis as { mygo?: Mygo }).mygo
}

// call calls NotesPage.method; a failure is dropped (the page has nothing
// to do about it), its result is the method's or undefined.
export function call(method: string, ...args: unknown[]): Promise<unknown> {
  const m = mygo()
  if (!m) return Promise.resolve(undefined)
  return m.call('NotesPage.' + method, ...args).catch(() => undefined)
}

// on hears the event name of Go.
export function on<T>(name: string, fn: (payload: T) => void) {
  mygo()?.on(name, fn)
}
