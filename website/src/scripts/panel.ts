// The search panel drawn by the page (design 5.8): the parts that never
// change are images cut from the app's screenshots (Colo's kit), the text and
// icons are drawn here. The hero, three feature scenes, the playable demo and
// the ?panel= check page all use this one component.

import { ITEMS, KIND_LABEL, evaluate, formatNumber, isFx, isFxPrefix, looksLikeMath, prettyExpr, search, type Item, type Lang } from "./search";

export interface Kit {
  img: Record<string, string>;
  size: Record<string, [number, number]>;
  sprite: { w: number; h: number; icons: Record<string, { x: number; px: number }> };
}

export interface PanelText {
  placeholder: string;
  no_results: string;
  hint: string;
  opened: string;
  copied: string;
  aria: string;
}

type CapKind = "open" | "run" | "copy" | "disabled";
type State = "list" | "empty" | "calc" | "fx" | "pending";

/** Top-left of each action capsule in the 1808 × 1238 px chrome image (frames.json, capsule_png_left_top). */
const CAP_AT: Record<Lang, Record<CapKind, [number, number]>> = {
  zh: { open: [1140, 945], run: [1140, 945], copy: [1088, 945], disabled: [1295, 945] },
  en: { open: [1087, 945], run: [1106, 945], copy: [993, 945], disabled: [1256, 945] },
};
/** The short (no results) window is 215 pt shorter: 430 px. */
const SHORT_DY = 430;
const ROWS = 10;
const OPS = /[+\-*/×÷%]/;

let uid = 0;
const h = <K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, parent?: Element) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  parent?.appendChild(e);
  return e;
};

const CHECK_SVG =
  '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/></svg>';

export class WebPanel {
  el: HTMLDivElement;
  input: HTMLInputElement;
  q = "";
  sel = 0;
  state: State = "list";
  results: Item[] = [];
  private grey = false;
  private last: number | null = null;
  private chrome: HTMLImageElement;
  private ph: HTMLDivElement;
  private qWrap: HTMLDivElement;
  private qText: Text;
  private rows: { el: HTMLDivElement; ic: HTMLSpanElement; name: HTMLSpanElement; lab: HTMLSpanElement }[] = [];
  private list: HTMLDivElement;
  private calc: HTMLDivElement;
  private calcImg: HTMLImageElement;
  private cl: HTMLDivElement;
  private cr: HTMLDivElement;
  private empty: HTMLDivElement;
  private et: HTMLDivElement;
  private eh: HTMLDivElement;
  private cap: HTMLImageElement;
  private toastEl: HTMLDivElement;
  private toastText: HTMLSpanElement;
  private id = ++uid;

  constructor(public lang: Lang, private kit: Kit, private text: PanelText) {
    const el = (this.el = h("div", "wp"));
    el.style.setProperty("--wp-sel", `url("${kit.img["selected-row"]}")`);
    el.style.setProperty("--wp-sprite", `url("${kit.img.icons}")`);
    el.style.setProperty("--wp-sprite-size", `${kit.sprite.w / 2}px ${kit.sprite.h / 2}px`);
    this.chrome = h("img", "wp-chrome", el);
    this.chrome.alt = "";
    this.chrome.src = kit.img["panel-475"];
    const win = h("div", "wp-win", el);

    el.classList.add(lang);
    this.ph = h("div", "wp-ph", win);
    this.ph.textContent = text.placeholder;

    this.qWrap = h("div", "wp-q", win);
    const qt = h("span", "wp-qt", this.qWrap);
    this.qText = document.createTextNode("");
    qt.append(this.qText);
    h("span", "wp-caret", qt);

    const input = (this.input = h("input", "wp-in", win));
    input.type = "text";
    input.autocomplete = "off";
    input.spellcheck = false;
    input.setAttribute("autocapitalize", "off");
    input.setAttribute("autocorrect", "off");
    input.setAttribute("aria-label", text.aria);
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-expanded", "true");
    input.tabIndex = -1;

    this.list = h("div", "wp-list", win);
    this.list.id = `wp-list-${this.id}`;
    this.list.setAttribute("role", "listbox");
    input.setAttribute("aria-controls", this.list.id);
    for (let i = 0; i < ROWS; i++) {
      const row = h("div", "wp-row", this.list);
      row.id = `wp-opt-${this.id}-${i}`;
      row.setAttribute("role", "option");
      row.style.top = `${66.5 + 40 * i}px`;
      const ic = h("span", "wp-ic", row);
      const name = h("span", "wp-name", row);
      const lab = h("span", "wp-lab", row);
      this.rows.push({ el: row, ic, name, lab });
    }

    this.calc = h("div", "wp-calc", win);
    this.calcImg = h("img", "", this.calc);
    this.calcImg.alt = "";
    this.cl = h("div", "wp-cl", this.calc);
    this.cr = h("div", "wp-cr", this.calc);

    this.empty = h("div", "wp-empty", win);
    this.et = h("div", "wp-et", this.empty);
    this.eh = h("div", "wp-eh", this.empty);
    // The app centres the hint without the full stop's empty half (5.8).
    if (text.hint.endsWith("。")) {
      this.eh.append(text.hint.slice(0, -1));
      h("span", "fs", this.eh).textContent = "。";
    } else this.eh.textContent = text.hint;

    this.toastEl = h("div", "wp-toast", win);
    this.toastEl.setAttribute("role", "status");
    this.toastEl.setAttribute("aria-live", "polite");
    this.toastEl.insertAdjacentHTML("afterbegin", CHECK_SVG);
    this.toastText = h("span", "", this.toastEl);

    this.cap = h("img", "wp-cap", el);
    this.cap.alt = "";
    this.setQuery("");
  }

  /** The images this panel shows, to wait for before it appears. */
  get images(): HTMLImageElement[] {
    return [this.chrome, this.cap];
  }

  /** Preloads every state's images (both chromes, all capsules, both cards). */
  warm() {
    const k = this.kit.img;
    for (const n of ["panel-260", "calc-card", "calc-card-e1", "capsule-run", "capsule-copy", "capsule-disabled"]) {
      if (k[n]) new Image().src = k[n];
    }
  }

  setQuery(q: string) {
    this.q = q;
    const t = q.trim();
    this.grey = false;
    if (!t) {
      this.last = null;
      this.results = search("", this.lang);
      this.state = "list";
      this.sel = 0;
    } else if (isFx(q)) {
      this.state = "fx";
    } else if (isFxPrefix(q)) {
      this.state = "pending";
    } else if (looksLikeMath(q)) {
      const v = OPS.test(t) ? evaluate(t) : null;
      if (v !== null) {
        this.last = v;
        this.state = "calc";
      } else if (this.last !== null) {
        this.state = "calc";
        this.grey = true;
      } else this.state = "pending";
    } else {
      this.last = null;
      this.results = search(q, this.lang).slice(0, ROWS);
      this.state = this.results.length ? "list" : "empty";
      this.sel = 0;
    }
    this.render();
  }

  /** ↑ / ↓: no wrapping (5.9). */
  move(d: number) {
    if (this.state !== "list") return;
    const n = Math.min(this.results.length, ROWS);
    const s = Math.max(0, Math.min(n - 1, this.sel + d));
    if (s !== this.sel) {
      this.sel = s;
      this.render();
    }
  }

  select(i: number) {
    if (this.state !== "list" || i >= this.results.length) return;
    this.sel = i;
    this.render();
  }

  /** What ↵ would act on. */
  current(): { kind: "item"; item: Item; name: string } | { kind: "answer" } | null {
    if (this.state === "list") {
      const item = this.results[this.sel];
      return item ? { kind: "item", item, name: item[this.lang] } : null;
    }
    if ((this.state === "calc" && !this.grey) || this.state === "fx") return { kind: "answer" };
    return null;
  }

  rowIndex(target: EventTarget | null): number {
    const row = (target as Element | null)?.closest?.(".wp-row");
    return row ? this.rows.findIndex((r) => r.el === row) : -1;
  }

  /** The "Opened …" capsule, as ↵ on an app shows it. */
  toastOpened(name: string) {
    this.toast(this.text.opened.replace("{name}", name));
  }

  toast(msg: string | null) {
    if (msg !== null) this.toastText.textContent = msg;
    this.toastEl.classList.toggle("on", msg !== null);
  }

  /** The caret stays lit while typing and blinks when typing stops. */
  typing(on: boolean) {
    this.el.classList.toggle("typing", on);
  }

  private render() {
    const { state, lang, kit } = this;
    const short = state === "empty";
    this.el.classList.toggle("short", short);
    const chrome = kit.img[short ? "panel-260" : "panel-475"];
    if (this.chrome.getAttribute("src") !== chrome) this.chrome.src = chrome;

    this.ph.hidden = this.q !== "";
    this.qText.data = this.q;

    const showRows = state === "list";
    const labels = KIND_LABEL[lang];
    const icons = kit.sprite.icons;
    this.rows.forEach((r, i) => {
      const item = showRows ? this.results[i] : undefined;
      r.el.hidden = !item;
      if (!item) {
        r.el.classList.remove("sel");
        r.el.setAttribute("aria-selected", "false");
        return;
      }
      const sel = i === this.sel;
      r.el.classList.toggle("sel", sel);
      r.el.setAttribute("aria-selected", String(sel));
      const name = item[lang];
      const label = labels[item.kind];
      if (r.name.textContent !== name) r.name.textContent = name;
      if (r.lab.textContent !== label) r.lab.textContent = label;
      r.el.setAttribute("aria-label", lang === "zh" ? `${name}，${label}` : `${name}, ${label}`);
      const ic = icons[item.icon];
      if (ic) {
        r.ic.classList.toggle("sm", ic.px < 52);
        r.ic.style.backgroundPosition = `${-ic.x / 2}px 0`;
      }
    });
    if (showRows && this.results[this.sel]) this.input.setAttribute("aria-activedescendant", this.rows[this.sel].el.id);
    else this.input.removeAttribute("aria-activedescendant");

    const card = state === "calc" || state === "fx";
    this.calc.classList.toggle("on", card);
    if (card) {
      const img = kit.img[state === "fx" ? "calc-card-e1" : "calc-card"];
      if (this.calcImg.getAttribute("src") !== img) this.calcImg.src = img;
      this.cl.hidden = this.cr.hidden = state === "fx";
      if (state === "calc") {
        this.cl.textContent = prettyExpr(this.q.trim());
        this.cr.textContent = this.last === null ? "" : formatNumber(this.last, lang);
        this.cr.classList.toggle("grey", this.grey);
      }
    }

    this.empty.classList.toggle("on", short);
    if (short) {
      // The opening quote gets its own span: the app leaves a gap before it (5.8).
      const t = this.text.no_results.replace("{q}", this.q.trim());
      const i = t.indexOf("“");
      if (i < 0) this.et.textContent = t;
      else {
        this.et.replaceChildren(t.slice(0, i));
        h("span", "oq", this.et).textContent = "“";
        this.et.append(t.slice(i + 1));
      }
    }

    let cap: CapKind = "disabled";
    if (state === "list" && this.results[this.sel]) cap = this.results[this.sel].kind === "system" || this.results[this.sel].kind === "window" ? "run" : "open";
    else if ((state === "calc" && !this.grey) || state === "fx") cap = "copy";
    const name = `capsule-${cap}`;
    const url = kit.img[name];
    const [w, hh] = kit.size[name] ?? [0, 0];
    const [x, y] = CAP_AT[lang][cap];
    if (this.cap.getAttribute("src") !== url) this.cap.src = url;
    this.cap.style.width = `${w / 2}px`;
    this.cap.style.height = `${hh / 2}px`;
    this.cap.style.left = `${x / 2}px`;
    this.cap.style.top = `${(y - (short ? SHORT_DY : 0)) / 2}px`;
  }
}

export { ITEMS };
