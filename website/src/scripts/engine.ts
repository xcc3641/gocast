// The little script engine behind every demo on the page (design 5.7).
//
// A Scene owns a clock in milliseconds. Scripts are async functions that
// `await s.at(t)` to wait for a moment on that clock; everything that moves
// (windows, the key hint, the pointer) is a tween on the same clock. One
// requestAnimationFrame loop advances the clocks of the scenes that are
// running, so pausing a scene freezes everything in it mid-move, and nothing
// here depends on CSS transitions.

export type Ease = (x: number) => number;

/** Thrown into a script when its scene is stopped or restarted. */
export class Abort extends Error {}
/** Thrown when a frame didn't load in time: the caller skips the segment. */
export class Skip extends Error {}

export const linear: Ease = (x) => x;

/** CSS cubic-bezier(x1, y1, x2, y2). */
export function bezier(x1: number, y1: number, x2: number, y2: number): Ease {
  const cx = 3 * x1, bx = 3 * (x2 - x1) - cx, ax = 1 - cx - bx;
  const cy = 3 * y1, by = 3 * (y2 - y1) - cy, ay = 1 - cy - by;
  const sx = (t: number) => ((ax * t + bx) * t + cx) * t;
  const sy = (t: number) => ((ay * t + by) * t + cy) * t;
  const dx = (t: number) => (3 * ax * t + 2 * bx) * t + cx;
  return (x: number) => {
    if (x <= 0) return 0;
    if (x >= 1) return 1;
    let t = x;
    for (let i = 0; i < 8; i++) {
      const e = sx(t) - x;
      if (Math.abs(e) < 1e-6) break;
      const d = dx(t);
      if (Math.abs(d) < 1e-6) break;
      t -= e / d;
    }
    // Newton can wander on flat curves; fall back to bisection.
    if (Math.abs(sx(t) - x) > 1e-4) {
      let lo = 0, hi = 1;
      t = x;
      for (let i = 0; i < 30; i++) {
        if (sx(t) < x) lo = t; else hi = t;
        t = (lo + hi) / 2;
      }
    }
    return sy(t);
  };
}

export const easeOut = bezier(0, 0, 0.58, 1);
export const camEase = bezier(0.65, 0, 0.35, 1);

export const clamp = (v: number, a = 0, b = 1) => Math.min(b, Math.max(a, v));
export const lerp = (a: number, b: number, t: number) => a + (b - a) * t;

interface Tween {
  start: number;
  dur: number;
  ease: Ease;
  fn: (v: number) => void;
  dead?: boolean;
}

interface Wait {
  at: number;
  res: () => void;
  rej: (e: unknown) => void;
}

const scenes = new Set<Scene>();
let rafId = 0;
let last = 0;

function loop(ts: number) {
  const dt = last ? Math.min(ts - last, 100) : 16;
  last = ts;
  let any = false;
  for (const s of scenes) {
    if (s.ticking) {
      s.advance(dt);
      any = true;
    }
  }
  if (any) rafId = requestAnimationFrame(loop);
  else {
    rafId = 0;
    last = 0;
  }
}

function kick() {
  if (!rafId) {
    last = 0;
    rafId = requestAnimationFrame(loop);
  }
}

/** ?debug=timing: every logged step goes to the console and window.__timing. */
const TIMING = typeof location !== "undefined" && /[?&]debug=timing\b/.test(location.search);
declare global {
  interface Window {
    __timing?: { scene: string; what: string; t: number; clock: number; real: number }[];
  }
}
if (TIMING) window.__timing = [];

export class Scene {
  /** The clock, ms since the scene's script (or segment) started. */
  now = 0;
  /** Where the script is: the time of the last `at` that resolved. */
  cursor = 0;
  /** Paused: the clock stands still until resume(). */
  held = false;
  /** Waiting for an image: the clock stands still. */
  stalled = false;
  /** Called after every advance, e.g. to move a progress bar. */
  onTick?: (now: number) => void;
  private tweens: Tween[] = [];
  private waits: Wait[] = [];
  private gen = 0;
  private realStart = 0;

  constructor(public name: string) {
    scenes.add(this);
  }

  /** Stops whatever is running and starts `script` from 0. Resolves true when it ran to the end. */
  async run(script: (s: Scene) => Promise<void>): Promise<boolean> {
    this.stop();
    const gen = this.gen;
    this.reset();
    try {
      await script(this);
      return gen === this.gen;
    } catch (e) {
      if (e instanceof Abort) return false;
      throw e;
    }
  }

  /** Something to do, and nothing holding the clock. */
  get ticking() {
    return !this.held && !this.stalled && (this.waits.length > 0 || this.tweens.length > 0);
  }

  /** Clock back to 0 (between segments of one long script). Tweens already running keep their times relative to the new zero. */
  reset() {
    for (const t of this.tweens) t.start -= this.now;
    this.now = 0;
    this.cursor = 0;
    this.realStart = performance.now();
  }

  /** Aborts the script; tweens are dropped where they are. */
  stop() {
    this.gen++;
    const w = this.waits;
    this.waits = [];
    for (const x of w) x.rej(new Abort());
    this.tweens = [];
    this.stalled = false;
  }

  pause() {
    this.held = true;
  }

  resume() {
    this.held = false;
    kick();
  }

  /** Waits until the clock reaches `t`. */
  at(t: number): Promise<void> {
    const gen = this.gen;
    if (this.now >= t) {
      this.cursor = Math.max(this.cursor, t);
      return Promise.resolve();
    }
    return new Promise((res, rej) => {
      this.waits.push({
        at: t,
        res: () => {
          if (gen !== this.gen) return rej(new Abort());
          this.cursor = t;
          res();
        },
        rej,
      });
      this.waits.sort((a, b) => a.at - b.at);
      kick();
    });
  }

  wait(ms: number) {
    return this.at(this.cursor + ms);
  }

  /** Runs `fn(eased progress)` from `start` (default: the script's cursor) for `dur` ms. */
  tween(dur: number, ease: Ease, fn: (v: number) => void, start = this.cursor): Tween {
    const tw: Tween = { start, dur, ease, fn };
    this.tweens.push(tw);
    this.apply(tw);
    if (tw.dead) this.tweens = this.tweens.filter((t) => t !== tw);
    else kick();
    return tw;
  }

  cancel(tw?: Tween) {
    if (!tw) return;
    tw.dead = true;
    this.tweens = this.tweens.filter((t) => t !== tw);
  }

  /** Holds the clock until the images have loaded; after 3 s of real time gives up with Skip. */
  async need(imgs: HTMLImageElement[]): Promise<void> {
    const gen = this.gen;
    const pending = imgs.filter((i) => !(i.complete && i.naturalWidth > 0));
    if (!pending.length) return;
    for (const i of pending) if (!i.getAttribute("src") && i.dataset.src) i.src = i.dataset.src;
    this.stalled = true;
    const loaded = Promise.all(
      pending.map(
        (i) =>
          new Promise<boolean>((res) => {
            if (i.complete && i.naturalWidth > 0) return res(true);
            i.addEventListener("load", () => res(true), { once: true });
            i.addEventListener("error", () => res(false), { once: true });
          }),
      ),
    ).then((r) => r.every(Boolean));
    const ok = await Promise.race([loaded, new Promise<boolean>((r) => setTimeout(() => r(false), 3000))]);
    if (gen !== this.gen) throw new Abort();
    this.stalled = false;
    kick();
    if (!ok) throw new Skip();
  }

  log(what: string) {
    if (!TIMING) return;
    const e = { scene: this.name, what, t: this.cursor, clock: Math.round(this.now), real: Math.round(performance.now() - this.realStart) };
    window.__timing!.push(e);
    console.log(`[timing] ${this.name} ${what} @${(e.t / 1000).toFixed(2)}s clock ${e.clock} real ${e.real}`);
  }

  private apply(tw: Tween) {
    if (this.now < tw.start) return;
    const x = tw.dur > 0 ? clamp((this.now - tw.start) / tw.dur) : 1;
    tw.fn(tw.ease(x));
    if (x >= 1) tw.dead = true;
  }

  /** Called by the frame loop. */
  advance(dt: number) {
    this.now += dt;
    // Resolve waits in time order; a resolved script may add tweens and
    // waits of its own, which the microtask run after this frame handles.
    while (this.waits.length && this.waits[0].at <= this.now) this.waits.shift()!.res();
    for (const tw of this.tweens) if (!tw.dead) this.apply(tw);
    this.tweens = this.tweens.filter((t) => !t.dead);
    this.onTick?.(this.now);
  }
}
