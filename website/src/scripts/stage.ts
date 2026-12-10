// The virtual screen (design 5.2) and the parts every demo is made of (5.7):
// screenshot windows, the web-drawn panel, the key hint, the pointer and the
// typing rhythm. Coordinates are points on the 1512 × 982 screen.

import { Scene, bezier, clamp, easeOut, linear, lerp } from "./engine";
import { WebPanel, type Kit, type PanelText } from "./panel";
import type { Lang } from "./search";

export const SCREEN_W = 1512;
export const SCREEN_H = 982;

type WinKind = "term" | "clip" | "notes";

/** Window box inside its screenshot (frames.json window_px / 2) and the screenshot's size, in points. */
const WIN_GEOM: Record<WinKind | "panel", { off: [number, number]; png: [number, number]; size: [number, number] }> = {
  panel: { off: [131.5, 48], png: [904, 619], size: [640, 475] },
  clip: { off: [71.5, 48], png: [904, 619], size: [761, 475] },
  term: { off: [56.5, 38], png: [868, 681], size: [755, 569] },
  notes: { off: [23, 16], png: [606, 486], size: [560, 440] },
};

/** Where the windows sit on the hero screen (window box top-left, 5.2). */
export const HOME: Record<WinKind | "panel", [number, number]> = {
  panel: [436, 216],
  clip: [376, 216],
  term: [378.5, 32],
  notes: [396, 440],
};

/** Window centers, for the feature cameras. */
export function center(kind: WinKind | "panel", at = HOME[kind]): [number, number] {
  const s = WIN_GEOM[kind].size;
  return [at[0] + s[0] / 2, at[1] + s[1] / 2];
}

const termIn = bezier(0.2, 0.8, 0.2, 1);
const termOut = bezier(0.4, 0, 1, 1);
const mouseEase = bezier(0.3, 0.1, 0.2, 1);

const h = <K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, parent?: Element) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  parent?.appendChild(e);
  return e;
};

/** A window drawn from screenshots: one <img> per frame, one shown at a time. */
export class Win {
  el: HTMLDivElement;
  imgs: Record<string, HTMLImageElement> = {};
  cur: string | null = null;
  shown = false;
  private x = 0;
  private y = 0;
  private dy = 0;

  constructor(public kind: WinKind, frames: string[], img: Record<string, string>, parent: Element) {
    this.el = h("div", `win w-${kind}`, parent);
    for (const f of frames) {
      const url = img[f];
      if (!url) continue;
      const i = h("img", "", this.el);
      i.alt = "";
      i.decoding = "async";
      i.draggable = false;
      i.dataset.src = url;
      this.imgs[f] = i;
    }
    this.place(...HOME[kind]);
  }

  /** Starts loading every frame. */
  load() {
    for (const i of Object.values(this.imgs)) if (!i.getAttribute("src")) i.src = i.dataset.src!;
  }

  has(f: string) {
    return f in this.imgs;
  }

  img(f: string) {
    return this.imgs[f];
  }

  /** Puts the window box's top-left at (x, y). */
  place(x: number, y: number) {
    const [ox, oy] = WIN_GEOM[this.kind].off;
    this.x = x - ox;
    this.y = y - oy;
    this.paint();
  }

  private paint() {
    this.el.style.transform = `translate(${this.x}px, ${this.y + this.dy}px)`;
  }

  /** Switches frames at once (5.7.2: the app changes in one go). */
  frame(f: string) {
    if (!this.imgs[f]) return;
    for (const [k, i] of Object.entries(this.imgs)) {
      i.classList.toggle("on", k === f);
      i.style.opacity = "";
      i.style.zIndex = "";
    }
    this.cur = f;
  }

  /** Cross-fades to frame `f` (the terminal log growing, the note scrolling). */
  crossfade(s: Scene, f: string, ms: number) {
    const next = this.imgs[f];
    if (!next || f === this.cur) return;
    next.style.zIndex = "1";
    next.style.opacity = "0";
    next.classList.add("on");
    s.tween(ms, linear, (v) => {
      next.style.opacity = String(v);
      if (v >= 1) this.frame(f);
    });
  }

  private set(op: number, dy: number) {
    this.el.style.opacity = String(op);
    this.el.classList.toggle("on", op > 0);
    this.dy = dy;
    this.paint();
  }

  showNow(f?: string) {
    if (f) this.frame(f);
    this.shown = true;
    this.set(1, 0);
  }

  hideNow() {
    this.shown = false;
    this.set(0, 0);
  }

  /** The screenshot's top-left on the screen. */
  pngAt(): [number, number] {
    return [this.x, this.y];
  }

  /** 5.7.1: the terminal drops 12 pt in 180 ms; the others just appear in 80 ms (`ms` overrides). Returns the time it ends. */
  show(s: Scene, f?: string, ms?: number): number {
    if (f) this.frame(f);
    this.shown = true;
    const dur = ms ?? (this.kind === "term" ? 180 : 80);
    if (this.kind === "term") s.tween(dur, termIn, (v) => this.set(v, -12 * (1 - v)));
    else s.tween(dur, linear, (v) => this.set(v, 0));
    return s.cursor + dur;
  }

  hide(s: Scene): number {
    if (!this.shown) return s.cursor;
    this.shown = false;
    if (this.kind === "term") s.tween(120, termOut, (v) => this.set(1 - v, -8 * v));
    else s.tween(60, linear, (v) => this.set(1 - v, 0));
    return s.cursor + (this.kind === "term" ? 120 : 60);
  }
}

/** The web-drawn panel placed on a screen, with the same show / hide as a window. */
export class PanelWin {
  el: HTMLDivElement;
  shown = false;

  constructor(public panel: WebPanel, parent: Element) {
    this.el = h("div", "win w-panel", parent);
    this.el.append(panel.el);
    this.place(...HOME.panel);
  }

  place(x: number, y: number) {
    const [ox, oy] = WIN_GEOM.panel.off;
    this.el.style.transform = `translate(${x - ox}px, ${y - oy}px)`;
  }

  private set(op: number) {
    this.el.style.opacity = String(op);
    this.el.classList.toggle("on", op > 0);
  }

  showNow() {
    this.shown = true;
    this.set(1);
  }

  hideNow() {
    this.shown = false;
    this.set(0);
  }

  show(s: Scene) {
    this.shown = true;
    s.tween(80, linear, (v) => this.set(v));
  }

  hide(s: Scene): number {
    if (!this.shown) return s.cursor;
    this.shown = false;
    s.tween(60, linear, (v) => this.set(1 - v));
    return s.cursor + 60;
  }
}

/** Key names as the caps show them (copy 12.2). Words get the smaller size. */
const WORD = new Set(["Space", "esc"]);

/** The key hint (5.7.3). It lives in CSS pixels, outside the scaled screen. */
export class Hud {
  pos: HTMLDivElement;
  el: HTMLDivElement;
  private caps: HTMLSpanElement[] = [];
  private op = 0;
  private fade?: ReturnType<Scene["tween"]>;
  private fadeAt = -Infinity;
  private onPress?: (s: Scene) => void;

  constructor(parent: Element, onPress?: (s: Scene) => void) {
    this.pos = h("div", "hud-pos", parent);
    this.pos.setAttribute("aria-hidden", "true");
    this.el = h("div", "hud", this.pos);
    this.onPress = onPress;
  }

  private setOp(op: number, ty: number) {
    this.op = op;
    this.el.style.opacity = String(op);
    this.el.style.transform = `translate(-50%, ${ty}px)`;
  }

  hideNow() {
    this.setOp(0, 6);
    this.fadeAt = -Infinity;
  }

  /** "HUD ⌘ Space" at the script's cursor. */
  press(s: Scene, keys: string[]) {
    const t = s.cursor;
    this.onPress?.(s);
    s.cancel(this.fade);
    const visible = this.op > 0 && t < this.fadeAt;
    // Swap the caps.
    this.el.textContent = "";
    this.caps = keys.map((k) => {
      const c = h("span", WORD.has(k) ? "cap word" : "cap", this.el);
      c.textContent = k;
      return c;
    });
    if (!visible) {
      const from = this.op;
      s.tween(140 * (1 - from), easeOut, (v) => {
        const o = lerp(from, 1, v);
        this.setOp(o, 6 * (1 - o));
      });
    }
    // Press 60 ms after it shows: down in 90 ms, back up in 120 ms.
    const caps = this.caps;
    const setK = (k: number) => caps.forEach((c) => c.style.setProperty("--k", String(k)));
    setK(0);
    s.tween(90, easeOut, (v) => setK(v), t + 60);
    s.tween(120, easeOut, (v) => setK(1 - v), t + 150);
    // Hold 900 ms after the press, then fade out in 200 ms.
    this.fadeAt = t + 60 + 900;
    this.fade = s.tween(200, linear, (v) => this.setOp(1 - v, 0), this.fadeAt);
  }
}

/** The pointer (5.7.5): drawn by us, 1.5×, tip at its (x, y). */
export class Mouse {
  el: SVGSVGElement;
  x = 1000;
  y = 720;
  private sc = 1;
  private op = 0;

  constructor(parent: Element) {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("class", "mouse");
    svg.setAttribute("viewBox", "-1 -1 15 22");
    svg.setAttribute("width", "22.5");
    svg.setAttribute("height", "33");
    svg.setAttribute("aria-hidden", "true");
    const poly = document.createElementNS(ns, "polygon");
    poly.setAttribute("points", "0,0 0,17 4.2,13.2 7,19.5 9.6,18.4 6.9,12.3 12.3,12.3");
    poly.setAttribute("fill", "#000");
    poly.setAttribute("stroke", "#fff");
    poly.setAttribute("stroke-width", "1.2");
    poly.setAttribute("stroke-linejoin", "round");
    svg.append(poly);
    parent.append(svg);
    this.el = svg;
    this.paint();
  }

  private paint() {
    // The viewBox starts at -1, so the tip is 1.5 px in from the corner.
    this.el.style.transform = `translate(${this.x - 1.5}px, ${this.y - 1.5}px) scale(${this.sc})`;
    this.el.style.opacity = String(this.op);
  }

  get visible() {
    return this.op > 0;
  }

  hideNow() {
    this.op = 0;
    this.sc = 1;
    this.paint();
  }

  show(s: Scene, x?: number, y?: number) {
    if (x !== undefined && y !== undefined) {
      this.x = x;
      this.y = y;
    }
    const from = this.op;
    s.tween(150 * (1 - from), linear, (v) => {
      this.op = lerp(from, 1, v);
      this.paint();
    });
  }

  hide(s: Scene) {
    const from = this.op;
    if (!from) return;
    s.tween(150 * from, linear, (v) => {
      this.op = from * (1 - v);
      this.paint();
    });
  }

  /** Moves along a gently bent path; resolves on arrival. */
  async move(s: Scene, x: number, y: number) {
    const x0 = this.x, y0 = this.y;
    const dx = x - x0, dy = y - y0;
    const dist = Math.hypot(dx, dy);
    const dur = clamp(350 + dist * 0.6, 450, 1000);
    // Control point: off the midpoint, 8 % of the distance to the left of travel.
    const nx = dist ? dy / dist : 0, ny = dist ? -dx / dist : 0;
    const cx = x0 + dx / 2 + nx * dist * 0.08;
    const cy = y0 + dy / 2 + ny * dist * 0.08;
    s.tween(dur, mouseEase, (t) => {
      const u = 1 - t;
      this.x = u * u * x0 + 2 * u * t * cx + t * t * x;
      this.y = u * u * y0 + 2 * u * t * cy + t * t * y;
      this.paint();
    });
    await s.wait(dur);
  }

  /** Presses 120 ms after arrival (down 70 ms, up 110 ms); resolves when the UI should react (press + 40 ms). */
  async click(s: Scene) {
    const t = s.cursor + 120;
    s.tween(70, easeOut, (v) => { this.sc = 1 - 0.14 * v; this.paint(); }, t);
    s.tween(110, easeOut, (v) => { this.sc = 0.86 + 0.14 * v; this.paint(); }, t + 70);
    await s.at(t + 40);
  }
}

export interface ScreenOpts {
  /** The hero's screen carries the wallpaper; feature frames paint their own. */
  wall?: boolean;
  menubar?: { tray: string; clock: string };
  panel?: { kit: Kit; text: PanelText; lang: Lang };
  term?: string[];
  clip?: string[];
  notes?: string[];
  img: Record<string, string>;
}

/** The 1512 × 982 screen: wallpaper, menu bar, windows, panel and pointer. */
export class Screen {
  el: HTMLDivElement;
  appName?: HTMLSpanElement;
  mbarR?: HTMLDivElement;
  panelWin?: PanelWin;
  panel?: WebPanel;
  term?: Win;
  clip?: Win;
  notes?: Win;
  mouse: Mouse;

  constructor(parent: Element, o: ScreenOpts) {
    const el = (this.el = h("div", o.wall ? "screen wall" : "screen", parent));
    if (o.menubar) {
      const bar = h("div", "mbar", el);
      bar.setAttribute("aria-hidden", "true");
      this.appName = h("span", "mbar-app", bar);
      const r = (this.mbarR = h("div", "mbar-r", bar));
      const tray = h("img", "", r);
      tray.alt = "";
      tray.src = o.menubar.tray;
      h("span", "", r).textContent = o.menubar.clock;
    }
    if (o.notes) this.notes = new Win("notes", o.notes, o.img, el);
    if (o.clip) this.clip = new Win("clip", o.clip, o.img, el);
    if (o.term) this.term = new Win("term", o.term, o.img, el);
    if (o.panel) {
      this.panel = new WebPanel(o.panel.lang, o.panel.kit, o.panel.text);
      this.panelWin = new PanelWin(this.panel, el);
    }
    this.mouse = new Mouse(el);
    // Only the panel is ever read out, and only while someone is playing with it (5.9).
    for (const w of this.wins) w.el.setAttribute("aria-hidden", "true");
    this.panelWin?.el.setAttribute("aria-hidden", "true");
  }

  get wins(): Win[] {
    return [this.term, this.clip, this.notes].filter(Boolean) as Win[];
  }

  /** Everything off at once: chapter clicks and stills (5.3). */
  clear() {
    for (const w of this.wins) w.hideNow();
    this.panelWin?.hideNow();
    this.panel?.setQuery("");
    this.panel?.toast(null);
    this.panel?.typing(false);
    this.mouse.hideNow();
    this.setApp("");
  }

  /**
   * Keeps the menu bar's app name and its right side inside the part of the
   * screen the camera shows (x .. x + w, in points), so they stay in view.
   */
  menuView(x: number, w: number) {
    if (!this.appName) return;
    this.appName.style.transform = `translateX(${x}px)`;
    this.mbarR!.style.transform = `translateX(${x + w - SCREEN_W}px)`;
  }

  setApp(name: string) {
    if (this.appName) this.appName.textContent = name;
  }

  /** Types one letter at a time on the 5.7.4 rhythm; resolves after the last letter. */
  async type(s: Scene, text: string, from = this.panel?.q ?? "") {
    const p = this.panel!;
    const gaps = [130, 170, 120, 150, 140];
    p.typing(true);
    for (let i = 0; i < text.length; i++) {
      if (i > 0) await s.wait(gaps[(i - 1) % gaps.length]);
      p.setQuery(from + text.slice(0, i + 1));
      s.log(`type "${from + text.slice(0, i + 1)}"`);
    }
    // Lit while typing; it starts blinking once the hands stop.
    s.tween(0, linear, () => p.typing(false), s.cursor + 530);
  }
}
