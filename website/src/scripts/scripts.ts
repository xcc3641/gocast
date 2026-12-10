// The scripts (design 5.3, 5.6, §7): what happens on which screen, and when.
// Times are seconds × 1000 from the start of each segment, as in the spec.

import { Scene, linear } from "./engine";
import { HOME, Hud, Screen } from "./stage";
import type { Lang } from "./search";

export interface Ctx {
  s: Scene;
  scr: Screen;
  hud: Hud;
  lang: Lang;
  /** "rili" / "cal" */
  typed: string;
  /** "日历" / "Calendar" */
  menuApp: string;
}

/** Click targets (frames.json click_points), screen points. */
export const SERVER_TAB: [number, number] = [578.25, 58.25];
export const PLUS: [number, number] = [1069.25, 58.25];
/** The table-of-contents dash in d1, in that screenshot's points. */
export const TOC_IN_D1: [number, number] = [569.25, 89.25];
/**
 * Where "Build and sign" will be in d1b (the open table-of-contents card).
 * d1b hasn't been shot yet, so this is a stand-in, relative to the dash;
 * replace it with the real point when d1b arrives.
 */
export const TOC_ROW_FROM_DASH: [number, number] = [-120, 0];

/** Segment lengths (5.3). */
// No moment of the hero shows an empty desktop for more than a second
// (counting the 100 ms between segments and the 600 ms camera move).
export const SEG_MS = [3800, 6900, 7000];

const typedFor = (lang: Lang) => ({
  apps: lang === "zh" ? ["rili", "fd"] : ["cal", "sys"],
  win: lang === "zh" ? ["zbp", "sd"] : ["left", "lock"],
});

// ---------------------------------------------------------------- hero

/** Segment 1, open apps (5.0 s). With `stopBeforeEnter`, it ends at the a3 moment (01 in the MacBook). */
export async function seg1(c: Ctx, stopBeforeEnter = false) {
  const { s, scr, hud } = c;
  const p = scr.panel!;
  await s.need(p.images);
  p.toast(null);
  await s.at(100);
  hud.press(s, ["⌘", "Space"]);
  s.log("HUD ⌘ Space");
  await s.at(200);
  p.setQuery("");
  scr.panelWin!.show(s);
  s.log("panel shows a1");
  await s.at(1100);
  await scr.type(s, c.typed);
  if (stopBeforeEnter) return;
  await s.at(2500);
  hud.press(s, ["↵"]);
  s.log("HUD ↵");
  await s.at(2600);
  p.toastOpened(c.menuApp);
  scr.setApp(c.menuApp);
  s.log("toast: Opened the app, menu bar shows it");
  // The panel stays up with the capsule for ~1.2 s; the loop then hides it.
  await s.at(SEG_MS[0]);
}

/** Segment 2, floating terminal (7.6 s). */
export async function seg2(c: Ctx) {
  const { s, scr, hud } = c;
  const t = scr.term!;
  await s.need(["b1", "b2", "b5", "b6"].map((f) => t.img(f)));
  await s.at(0);
  hud.press(s, ["⌃", "`"]);
  s.log("HUD ⌃ `");
  await s.at(100);
  t.show(s, "b1");
  s.log("terminal drops, b1");
  await s.at(1400);
  scr.mouse.show(s, 1000, 720);
  s.log("pointer fades in");
  await s.at(1500);
  await scr.mouse.move(s, ...SERVER_TAB);
  s.log("pointer arrives at server tab");
  await scr.mouse.click(s);
  t.frame("b2");
  s.log("click: b2");
  await s.at(3400);
  t.crossfade(s, "b5", 120);
  s.log("b2 → b5");
  await s.at(4000);
  scr.mouse.hide(s);
  s.log("pointer fades out");
  await s.at(4200);
  hud.press(s, ["⌃", "`"]);
  s.log("HUD ⌃ `");
  await s.at(4300);
  t.hide(s);
  s.log("terminal hides");
  await s.at(4900);
  hud.press(s, ["⌃", "`"]);
  s.log("HUD ⌃ `");
  await s.at(5000);
  t.show(s, "b6");
  s.log("terminal drops, b6");
  await s.at(SEG_MS[1]);
}

/** Segment 3, clipboard history (7.0 s). */
export async function seg3(c: Ctx) {
  const { s, scr, hud } = c;
  const cl = scr.clip!, n = scr.notes!;
  await s.need([n.img("n0"), n.img("n1"), cl.img("c1"), cl.img("c2"), cl.img("c3")]);
  n.frame("n0");
  n.show(s, undefined, 200);
  s.log("notes n0 fade in");
  await s.at(800);
  hud.press(s, ["⌃", "⌘", "V"]);
  s.log("HUD ⌃ ⌘ V");
  await s.at(900);
  cl.show(s, "c1");
  s.log("clipboard c1");
  await s.at(1900);
  hud.press(s, ["↓"]);
  cl.frame("c2");
  s.log("HUD ↓ c2");
  await s.at(2800);
  hud.press(s, ["↓"]);
  cl.frame("c3");
  s.log("HUD ↓ c3");
  await s.at(3700);
  hud.press(s, ["↑"]);
  cl.frame("c2");
  s.log("HUD ↑ c2");
  await s.at(4600);
  hud.press(s, ["↵"]);
  s.log("HUD ↵");
  await s.at(4700);
  cl.hide(s);
  n.frame("n1");
  s.log("clipboard hides, n1");
  await s.at(SEG_MS[2]);
}

export const SEGMENTS = [seg1, seg2, seg3];

/** Puts every window back where the hero has them. */
export function homeLayout(scr: Screen) {
  scr.term?.place(...HOME.term);
  scr.clip?.place(...HOME.clip);
  scr.notes?.place(...HOME.notes);
  scr.notes?.el.classList.remove("front");
}

/** The reduced-motion stills (5.3) and the 01/02 stills (5.6). */
export function heroStill(c: Ctx, seg: number, variant: "hero" | "steps" = "hero") {
  const { scr, hud } = c;
  scr.clear();
  hud.hideNow();
  homeLayout(scr);
  if (seg === 0) {
    scr.panelWin!.showNow();
    scr.panel!.setQuery(c.typed);
  } else if (seg === 1) {
    scr.term!.showNow(variant === "hero" ? "b2" : "b6");
  } else if (variant === "hero") {
    scr.notes!.showNow("n0");
    scr.clip!.showNow("c2");
  } else step3(c);
}

/** 03 in the MacBook: clipboard c3 and note d1 side by side, the note on top (5.6). */
export function step3(c: Ctx) {
  const { scr, hud } = c;
  scr.clear();
  hud.hideNow();
  const cl = scr.clip!, n = scr.notes!;
  cl.place(1512 * 0.3 - 761 / 2, 110);
  n.place(1512 * 0.68 - 560 / 2, 110);
  n.el.classList.add("front");
  cl.showNow("c3");
  n.showNow("d1");
}

// ------------------------------------------------------------- features

export type FeatureId = "open-apps" | "terminal" | "clipboard" | "notes" | "calculator" | "system";

export interface Feature {
  /** Which window the camera centers on. */
  main: "panel" | "term" | "clip" | "notes";
  frames: { term?: string[]; clip?: string[]; notes?: string[] };
  /** How the screen looks at 0.0. */
  init: (c: Ctx) => void;
  run: (c: Ctx) => Promise<void>;
  still: (c: Ctx) => void;
}

/** Waits until the panel's own images are in, then esc clears it. */
async function escClear(c: Ctx) {
  c.hud.press(c.s, ["esc"]);
  c.s.log("HUD esc");
  await c.s.wait(100);
  c.scr.panel!.setQuery("");
}

export function features(lang: Lang): Record<FeatureId, Feature> {
  const ty = typedFor(lang);
  return {
    "open-apps": {
      main: "panel",
      frames: {},
      init: ({ scr }) => scr.clear(),
      async run(c) {
        const { s, scr, hud } = c;
        await s.need(scr.panel!.images);
        await s.at(300);
        hud.press(s, ["⌘", "Space"]);
        await s.at(400);
        scr.panel!.setQuery("");
        scr.panelWin!.show(s);
        await s.at(1200);
        await scr.type(s, ty.apps[0]);
        await s.wait(1200);
        await escClear(c);
        await s.wait(400);
        await scr.type(s, ty.apps[1]);
      },
      still: ({ scr }) => {
        scr.clear();
        scr.panelWin!.showNow();
        scr.panel!.setQuery(ty.apps[1]);
      },
    },
    terminal: {
      main: "term",
      frames: { term: ["b1", "b3"] },
      init: ({ scr }) => scr.clear(),
      async run(c) {
        const { s, scr, hud } = c;
        const t = scr.term!;
        await s.need([t.img("b1"), t.img("b3")]);
        await s.at(300);
        hud.press(s, ["⌃", "`"]);
        await s.at(400);
        t.show(s, "b1");
        await s.at(1200);
        scr.mouse.show(s, 1000, 600);
        await s.at(1300);
        await scr.mouse.move(s, ...PLUS);
        await scr.mouse.click(s);
        t.frame("b3");
        await s.wait(300);
      },
      still: ({ scr }) => {
        scr.clear();
        scr.term!.showNow("b3");
      },
    },
    clipboard: {
      main: "clip",
      frames: { clip: ["c1", "c2", "c3"] },
      init: ({ scr }) => scr.clear(),
      async run(c) {
        const { s, scr, hud } = c;
        const cl = scr.clip!;
        await s.need(["c1", "c2", "c3"].map((f) => cl.img(f)));
        await s.at(300);
        hud.press(s, ["⌃", "⌘", "V"]);
        await s.at(400);
        cl.show(s, "c1");
        await s.at(1400);
        hud.press(s, ["↓"]);
        cl.frame("c2");
        await s.at(2400);
        hud.press(s, ["↓"]);
        cl.frame("c3");
      },
      still: ({ scr }) => {
        scr.clear();
        scr.clip!.showNow("c3");
      },
    },
    notes: {
      main: "notes",
      frames: { notes: ["d1", "d1b", "d2"] },
      init: ({ scr }) => {
        scr.clear();
        scr.notes!.showNow("d1");
      },
      async run(c) {
        const { s, scr } = c;
        const n = scr.notes!;
        const hasB = n.has("d1b");
        await s.need([n.img("d1"), n.img("d2"), ...(hasB ? [n.img("d1b")] : [])]);
        n.showNow("d1");
        const [px, py] = n.pngAt();
        const dash: [number, number] = [px + TOC_IN_D1[0], py + TOC_IN_D1[1]];
        await s.at(800);
        scr.mouse.show(s, dash[0] + 140, dash[1] + 250);
        await s.at(900);
        await scr.mouse.move(s, ...dash);
        await s.wait(150);
        if (hasB) {
          n.frame("d1b");
          await scr.mouse.move(s, dash[0] + TOC_ROW_FROM_DASH[0], dash[1] + TOC_ROW_FROM_DASH[1]);
        }
        await scr.mouse.click(s);
        n.crossfade(s, "d2", 160);
        await s.wait(200);
      },
      still: ({ scr }) => {
        scr.clear();
        scr.notes!.showNow("d2");
      },
    },
    calculator: {
      main: "panel",
      frames: {},
      init: ({ scr }) => {
        scr.clear();
        scr.panelWin!.showNow();
      },
      async run(c) {
        const { s, scr } = c;
        await s.need(scr.panel!.images);
        scr.panelWin!.showNow();
        scr.panel!.setQuery("");
        await s.at(400);
        await scr.type(s, "(12+8)*3");
        await s.wait(1400);
        await escClear(c);
        await s.wait(400);
        await scr.type(s, "100 usd in jpy");
      },
      still: ({ scr }) => {
        scr.clear();
        scr.panelWin!.showNow();
        scr.panel!.setQuery("100 usd in jpy");
      },
    },
    system: {
      main: "panel",
      frames: {},
      init: ({ scr }) => {
        scr.clear();
        scr.panelWin!.showNow();
      },
      async run(c) {
        const { s, scr } = c;
        await s.need(scr.panel!.images);
        scr.panelWin!.showNow();
        scr.panel!.setQuery("");
        await s.at(400);
        await scr.type(s, ty.win[0]);
        await s.wait(1200);
        await escClear(c);
        await s.wait(400);
        await scr.type(s, ty.win[1]);
      },
      still: ({ scr }) => {
        scr.clear();
        scr.panelWin!.showNow();
        scr.panel!.setQuery(ty.win[1]);
      },
    },
  };
}

export { linear };
