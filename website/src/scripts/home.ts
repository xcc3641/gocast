// The landing page: the hero's desktop picture with its three-segment loop,
// the zoom into the MacBook with 01 / 02 / 03 (design 5.1–5.6), the
// playable panel (5.9), the six feature scenes (§7), the nav's Download pill
// (§4) and the ?panel= check page (5.10).

import { Abort, Scene, Skip, camEase, clamp, lerp, linear } from "./engine";
import { readData, type Data } from "./data";
import { WebPanel } from "./panel";
import { HOME, Hud, SCREEN_H, SCREEN_W, Screen, center } from "./stage";
import { SEGMENTS, SEG_MS, features, heroStill, homeLayout, seg1, seg2, step3, type Ctx, type FeatureId } from "./scripts";

document.documentElement.classList.add("js");
const data = readData();
const params = new URLSearchParams(location.search);
const debugPanel = params.get("panel");


// ------------------------------------------------------------ media queries

const mq = (q: string) => matchMedia(q);
const reduceMq = mq("(prefers-reduced-motion: reduce)");
const desktopMq = mq("(min-width: 1100px) and (min-height: 700px) and (prefers-reduced-motion: no-preference)");
const phoneMq = mq("(max-width: 767px) and (prefers-reduced-motion: no-preference)");
const fineMq = mq("(hover: hover) and (pointer: fine)");
type Mode = "desktop" | "tablet" | "phone";
const mode = (): Mode => (desktopMq.matches ? "desktop" : phoneMq.matches ? "phone" : "tablet");

// ------------------------------------------------------------------ §4 nav

/** The Download pill shows once the hero's own button has scrolled away. */
function navPill() {
  const nav = document.getElementById("nav");
  const btn = document.getElementById("hero-dl");
  if (!nav || !btn || !("IntersectionObserver" in window)) {
    nav?.classList.add("pill-on");
    return;
  }
  new IntersectionObserver(([e]) => nav.classList.toggle("pill-on", !e.isIntersecting && e.boundingClientRect.top < 60), {
    rootMargin: "-60px 0px 0px 0px",
  }).observe(btn);
}

// ------------------------------------------------------------- 5.10 debug

/** ?panel=a1|a3|a4|e1|e2|e3|f1|f2: just the panel in that state, 1:1, on the capture backdrop. */
function panelPage(d: Data, state: string) {
  const zh = d.lang === "zh";
  const queries: Record<string, string> = {
    a1: "",
    a3: zh ? "rili" : "cal",
    a4: "qqqq",
    e1: "100 usd in jpy",
    e2: "(12+8)*3",
    e3: "(12+8)*",
    f1: zh ? "zbp" : "left",
    f2: zh ? "sd" : "lock",
  };
  const q = queries[state];
  if (q === undefined) return;
  document.documentElement.classList.add("panel-debug");
  const host = document.createElement("div");
  host.id = "panel-debug";
  document.body.append(host);
  const p = new WebPanel(d.lang, d, d.panel);
  host.append(p.el);
  // Typed one letter at a time, as in the app, so a half-typed sum keeps the last answer.
  for (let i = 1; i <= q.length; i++) p.setQuery(q.slice(0, i));
  p.typing(true); // a steady caret for the capture
  const imgs = [...host.querySelectorAll("img")];
  Promise.all(imgs.map((i) => i.decode().catch(() => undefined))).then(() =>
    document.documentElement.classList.add("panel-ready"),
  );
}

// -------------------------------------------------------------- the hero

/** Hero cameras (5.2): x of the left edge and the width shown, in points; y is always 0. */
interface Cam { x: number; w: number }
const SEG_CAMS: Cam[] = [
  { x: 396, w: 540 / 0.75 },
  { x: 359, w: 540 / 0.68 },
  { x: 356, w: 540 / 0.675 },
];
const FULL: Cam = { x: 0, w: SCREEN_W };

interface Rect { x: number; y: number; w: number; h: number }

function hero(d: Data) {
  const section = document.getElementById("hero")!;
  const pin = section.querySelector<HTMLElement>(".hero-pin")!;
  const ph = document.getElementById("stage-ph")!;
  const stage = document.getElementById("stage")!;
  const copy = section.querySelector<HTMLElement>(".hero-copy")!;
  const chapters = section.querySelector<HTMLElement>(".chapters")!;
  const tabs = [...section.querySelectorAll<HTMLButtonElement>(".chap")];
  const pauseBtn = section.querySelector<HTMLButtonElement>(".pause")!;
  const tryBtn = section.querySelector<HTMLButtonElement>(".try")!;
  const tryLabel = tryBtn.querySelector("span")!;
  const mb = ph.querySelector<HTMLElement>(".mb")!;
  const notch = ph.querySelector<HTMLElement>(".mb-notch")!;
  const shadow = ph.querySelector<HTMLElement>(".stage-shadow")!;
  const ring = ph.querySelector<HTMLElement>(".stage-ring")!;
  const stepsEl = document.getElementById("steps")!;
  const steps = [...stepsEl.querySelectorAll<HTMLElement>(".step")];
  const lang = d.lang;

  const scr = new Screen(stage, {
    wall: true,
    menubar: { tray: d.img.tray, clock: d.hero.clock },
    panel: { kit: d, text: d.panel, lang },
    term: ["b1", "b2", "b5", "b6"],
    clip: ["c1", "c2", "c3"],
    notes: ["n0", "n1", "d1"],
    img: d.img,
  });
  const s = new Scene("hero");
  const hud = new Hud(ph, (sc) => scr.mouse.hide(sc));
  const ctx: Ctx = { s, scr, hud, lang, typed: d.hero.typed, menuApp: d.hero.menu_app };
  scr.panel!.warm();

  // ---- state
  let m: Mode = mode();
  let reduce = reduceMq.matches;
  let seg = 0;
  let segStart = 0; // scene clock when the current segment's 0.0 was
  let segRunning = false;
  let cam: Cam = { ...SEG_CAMS[0] };
  let p = 0; // zoom progress (desktop)
  let F0: Rect = { x: 0, y: 0, w: 540, h: 600 };
  let F1: Rect = { x: 0, y: 0, w: 1080, h: 1080 * SCREEN_H / SCREEN_W };
  let pinW = innerWidth, pinH = innerHeight;
  let playing = false;
  let stepIdx = -1; // which of 01/02/03 owns the screen (-1: the hero loop)
  const holds = new Set<string>(); // why the hero loop is paused

  // ---- holds: off-screen, hidden tab, pause button, zoomed (5.3)
  const applyHolds = () => {
    if (holds.size) s.pause();
    else s.resume();
    ph.classList.toggle("held", holds.size > 0);
  };
  const hold = (why: string, on: boolean) => {
    if (on) holds.add(why);
    else holds.delete(why);
    applyHolds();
  };

  // ---- chapter bars
  const bars = tabs.map((t) => t.querySelector<HTMLElement>(".bar")!);
  const setBar = (i: number, v: number) => (bars[i].style.transform = `scaleX(${clamp(v)})`);
  const selectTab = (i: number) => {
    tabs.forEach((t, k) => {
      t.setAttribute("aria-selected", String(k === i));
      t.tabIndex = k === i ? 0 : -1;
      if (k !== i) setBar(k, 0);
    });
    if (!playing) stage.setAttribute("aria-label", d.hero.alts[i]);
  };
  s.onTick = (now) => {
    if (segRunning) setBar(seg, (now - segStart) / SEG_MS[seg]);
  };

  // ---- layout
  function measure() {
    m = mode();
    reduce = reduceMq.matches;
    section.dataset.mode = m;
    pinW = pin.clientWidth;
    pinH = pin.clientHeight;
    if (m === "desktop") {
      const pr = pin.getBoundingClientRect();
      const r = ph.getBoundingClientRect();
      F0 = { x: r.left - pr.left, y: r.top - pr.top, w: r.width, h: r.height };
      // The MacBook, its base and 01/02/03 below it have to fit under the nav.
      const stepsW = Math.min(1200, pinW - 48);
      stepsEl.style.width = `${stepsW}px`;
      const stepsH = stepsEl.offsetHeight;
      const room = pinH - 60 - 48 - 32 - stepsH;
      const W = Math.round(Math.min(1080, 0.82 * pinW, room / (SCREEN_H / SCREEN_W + 0.084)));
      const H = W * SCREEN_H / SCREEN_W;
      const block = W * 0.028 + H + W * 0.056 + 32 + stepsH;
      const top = 60 + Math.max(0, (pinH - 60 - block) / 2);
      F1 = { x: (pinW - W) / 2, y: top + W * 0.028, w: W, h: H };
      mb.style.setProperty("--W", `${W}px`);
      notch.style.setProperty("--W", `${W}px`);
      stepsEl.style.transform = `translate(${(pinW - stepsW) / 2}px, ${F1.y + H + W * 0.056 + 32}px)`;
      shadow.style.width = ring.style.width = `${F0.w}px`;
      shadow.style.height = ring.style.height = `${F0.h}px`;
      tryBtn.style.transform = `translate(${F0.x + 14}px, ${F0.y + F0.h - 14 - 30}px)`;
    } else {
      for (const el of [stepsEl, shadow, ring, tryBtn, mb, notch, stage, copy, chapters]) {
        el.style.transform = "";
        el.style.opacity = "";
      }
      stage.style.clipPath = "";
      stepsEl.style.width = "";
      shadow.style.width = ring.style.width = shadow.style.height = ring.style.height = "";
      const w = ph.clientWidth;
      if (m === "tablet") {
        mb.style.setProperty("--W", `${w}px`);
        notch.style.setProperty("--W", `${w}px`);
      }
      hud.pos.style.transform = "";
      steps.forEach((st) => st.classList.add("on"));
    }
    paint();
  }

  /** Puts the screen, the frame and everything around it where p and the camera say. */
  function paint() {
    if (m === "desktop") {
      const z = clamp(p / 0.7);
      const F: Rect = { x: lerp(F0.x, F1.x, z), y: lerp(F0.y, F1.y, z), w: lerp(F0.w, F1.w, z), h: lerp(F0.h, F1.h, z) };
      const c: Cam = { x: lerp(cam.x, FULL.x, z), w: lerp(cam.w, FULL.w, z) };
      const k = F.w / c.w;
      scr.menuView(c.x, c.w);
      scr.el.style.transform = `translate(${F.x - c.x * k}px, ${F.y}px) scale(${k})`;
      const r = lerp(14, 0, z);
      stage.style.clipPath = `inset(${F.y}px ${pinW - F.x - F.w}px ${pinH - F.y - F.h}px ${F.x}px round ${r}px)`;
      const fr = `translate(${F.x}px, ${F.y}px) scale(${F.w / F0.w}, ${F.h / F0.h})`;
      shadow.style.transform = fr;
      ring.style.transform = fr;
      const mbOp = clamp((p - 0.3) / 0.4);
      shadow.style.opacity = String(1 - mbOp);
      const mbT = `translate(${F.x}px, ${F.y}px) scale(${F.w / F1.w})`;
      mb.style.transform = notch.style.transform = mbT;
      mb.style.opacity = notch.style.opacity = String(mbOp);
      hud.pos.style.transform = `translate(${F.x + F.w / 2}px, ${F.y + F.h - 20}px)`;
      const fade = clamp(p / 0.35);
      copy.style.opacity = String(1 - fade);
      copy.style.transform = `translateY(${-40 * fade}px)`;
      chapters.style.opacity = tryBtn.style.opacity = String(1 - fade);
      chapters.style.visibility = tryBtn.style.visibility = fade >= 1 ? "hidden" : "";
      stepsEl.style.opacity = String(clamp((p - 0.7) / 0.3));
    } else {
      const w = ph.clientWidth;
      const c = m === "phone" ? cam : FULL;
      const k = w / c.w;
      scr.menuView(c.x, c.w);
      scr.el.style.transform = `translate(${-c.x * k}px, 0px) scale(${k})`;
    }
  }

  // ---- the camera
  let camTween: ReturnType<Scene["tween"]> | undefined;
  function moveCam(to: Cam, ms: number) {
    s.cancel(camTween);
    if (ms <= 0 || reduce) {
      cam = { ...to };
      paint();
      return;
    }
    const from = { ...cam };
    camTween = s.tween(ms, camEase, (v) => {
      cam = { x: lerp(from.x, to.x, v), w: lerp(from.w, to.w, v) };
      paint();
    });
  }

  // ---- the loop (5.3)
  function startLoop(from: number, camMs: number) {
    playing = false;
    stepIdx = -1;
    homeLayout(scr);
    s.run(async (sc) => {
      let i = from;
      let first = true;
      for (;;) {
        seg = i;
        selectTab(i);
        setBar(i, 0);
        if (!first || camMs) {
          moveCam(SEG_CAMS[i], first ? camMs : 600);
          await sc.wait(first ? camMs : 600);
        } else moveCam(SEG_CAMS[i], 0);
        first = false;
        if (reduce) {
          heroStill(ctx, i);
          setBar(i, 0);
          return;
        }
        sc.reset();
        segStart = 0;
        segRunning = true;
        try {
          await SEGMENTS[i](ctx);
        } catch (e) {
          if (!(e instanceof Skip)) throw e;
          sc.log(`segment ${i + 1} skipped: frames not loaded`);
        }
        segRunning = false;
        setBar(i, 1);
        // The last window goes away its own way, then 100 ms of desktop.
        let end = sc.cursor;
        for (const w of scr.wins) if (w.shown) end = Math.max(end, w.hide(sc));
        if (scr.panelWin!.shown) end = Math.max(end, scr.panelWin!.hide(sc));
        await sc.at(end);
        scr.panel?.toast(null);
        scr.setApp("");
        await sc.wait(100);
        i = (i + 1) % 3;
      }
    });
  }

  /** A chapter click: everything off at once, camera over, that segment from 0.0. */
  function jump(i: number) {
    if (playing) exitPlay(false);
    if (m === "desktop" && p > 0) return;
    hold("paused", false);
    setPaused(false);
    s.stop();
    segRunning = false;
    scr.clear();
    hud.hideNow();
    startLoop(i, reduce ? 0 : 600);
  }

  tabs.forEach((t, i) => {
    t.addEventListener("click", () => jump(i));
    t.addEventListener("keydown", (e) => {
      const n = tabs.length;
      let k = -1;
      if (e.key === "ArrowRight") k = (i + 1) % n;
      else if (e.key === "ArrowLeft") k = (i + n - 1) % n;
      else if (e.key === "Home") k = 0;
      else if (e.key === "End") k = n - 1;
      if (k < 0) return;
      e.preventDefault();
      tabs[k].focus();
      jump(k);
    });
  });

  // ---- pause / play (5.1); on phones a tap on the picture (6)
  function setPaused(on: boolean) {
    if (on) pauseBtn.dataset.paused = "";
    else delete pauseBtn.dataset.paused;
    pauseBtn.setAttribute("aria-label", on ? d.hero.play : d.hero.pause);
    hold("paused", on);
  }
  pauseBtn.addEventListener("click", () => setPaused(!holds.has("paused")));

  // ---- off-screen and hidden tab
  new IntersectionObserver(([e]) => hold("offscreen", !e.isIntersecting), { threshold: 0 }).observe(ph.querySelector(".stage") ? stage : ph);
  document.addEventListener("visibilitychange", () => {
    hold("hidden", document.hidden);
    if (document.hidden && playing) exitPlay();
  });

  // ---- scroll (5.4, 5.6)
  let stepTimer = 0;
  let stepScene: Scene | null = null;
  function onScroll() {
    if (m !== "desktop") return;
    const vh = pinH;
    const scrolled = -section.getBoundingClientRect().top;
    const np = clamp(scrolled / vh);
    const was = p;
    p = np;
    if (p > 0 && was === 0) {
      if (playing) exitPlay(false);
      hold("zoom", true);
    }
    if (p === 0 && was > 0) {
      // Back at the top: the current segment from 0.0.
      leaveSteps();
      hold("zoom", false);
      s.stop();
      scr.clear();
      hud.hideNow();
      startLoop(seg, 0);
    }
    // 01 / 02 / 03
    const z = (scrolled - vh) / (1.6 * vh);
    let k = -1;
    if (p >= 0.7) k = clamp(Math.floor(z * 3), 0, 2);
    steps.forEach((st, i) => {
      st.classList.toggle("on", i === k);
      const bar = st.querySelector<HTMLElement>(".bar")!;
      bar.style.transform = `scaleX(${i === k ? clamp(z * 3 - i) : 0})`;
    });
    if (k !== stepIdx) enterStep(k);
    paint();
  }

  function leaveSteps() {
    clearTimeout(stepTimer);
    stepIdx = -1;
  }

  /** A step owns the screen: its still at once, its script after 0.4 s there (5.6). */
  function enterStep(k: number) {
    clearTimeout(stepTimer);
    stepIdx = k;
    if (k < 0) {
      // Back above 0.7: the paused hero frame again.
      if (stepScene) stepScene.stop();
      return;
    }
    s.stop();
    segRunning = false;
    hud.hideNow();
    stepScene ??= new Scene("steps");
    stepScene.stop();
    stepStill(k);
    if (k === 2 || reduce) return;
    stepTimer = window.setTimeout(() => {
      if (stepIdx !== k) return;
      const sc = stepScene!;
      const c: Ctx = { ...ctx, s: sc };
      sc.run(async () => {
        scr.clear();
        homeLayout(scr);
        try {
          if (k === 0) await seg1(c, true);
          else await seg2(c);
        } catch (e) {
          if (e instanceof Skip) stepStill(k);
          else throw e;
        }
      });
    }, 400);
  }

  function stepStill(k: number) {
    scr.clear();
    homeLayout(scr);
    if (k === 0) {
      scr.panelWin!.showNow();
      scr.panel!.setQuery(ctx.typed);
    } else if (k === 1) {
      scr.term!.load();
      scr.term!.showNow("b6");
    } else {
      scr.clip!.load();
      scr.notes!.load();
      step3(ctx);
    }
  }

  let ticking = false;
  addEventListener(
    "scroll",
    () => {
      if (ticking) return;
      ticking = true;
      requestAnimationFrame(() => {
        ticking = false;
        onScroll();
      });
    },
    { passive: true },
  );

  // ---- the playable panel (5.9)
  const panel = scr.panel!;
  const input = panel.input;
  let idle = 0;
  let pointerIn = false;
  const canPlay = () => fineMq.matches && m !== "phone" && !(m === "desktop" && p > 0);

  function bumpIdle() {
    clearTimeout(idle);
    idle = window.setTimeout(() => exitPlay(), 5000);
  }

  function enterPlay(first?: string) {
    if (playing || !canPlay()) return;
    playing = true;
    leaveSteps();
    s.stop();
    segRunning = false;
    hud.hideNow();
    scr.mouse.hideNow();
    for (const w of scr.wins) w.hideNow();
    scr.setApp("");
    homeLayout(scr);
    seg = 0;
    selectTab(0);
    moveCam(SEG_CAMS[0], 300);
    panel.setQuery("");
    panel.toast(null);
    panel.typing(false);
    scr.panelWin!.showNow();
    // The panel window stays `visibility: visible` while it fades out after ↵,
    // so the field keeps the focus and the visitor can type on (5.9).
    scr.panelWin!.el.classList.add("keep");
    panel.el.classList.add("live");
    scr.panelWin!.el.removeAttribute("aria-hidden");
    stage.removeAttribute("role");
    stage.removeAttribute("aria-label");
    ph.classList.add("playing");
    tryLabel.textContent = d.hero.try_typing;
    tryBtn.setAttribute("aria-disabled", "true");
    tryBtn.tabIndex = -1;
    input.tabIndex = 0;
    input.value = first ?? "";
    input.focus({ preventScroll: true });
    if (first) panel.setQuery(first);
    bumpIdle();
  }

  function exitPlay(restart = true) {
    if (!playing) return;
    playing = false;
    reopening = false;
    clearTimeout(idle);
    clearTimeout(reopen);
    scr.panelWin!.el.classList.remove("keep");
    panel.el.classList.remove("live");
    input.tabIndex = -1;
    if (document.activeElement === input) input.blur();
    input.value = "";
    scr.panelWin!.el.setAttribute("aria-hidden", "true");
    stage.setAttribute("role", "img");
    ph.classList.remove("playing");
    tryLabel.textContent = d.hero.try;
    tryBtn.removeAttribute("aria-disabled");
    tryBtn.tabIndex = 0;
    s.stop();
    scr.clear();
    hud.hideNow();
    selectTab(0);
    if (restart) startLoop(0, 0);
  }

  let reopen = 0;
  /** Between ↵ on an item and the panel coming back: the query that was open. */
  let reopening = false;
  let openedQuery = "";
  /**
   * The visitor types while the panel is on its way out and back: drop the
   * rest of that, show the panel now, and the new letters start a new search.
   */
  function cancelReopen() {
    if (!reopening) return;
    reopening = false;
    s.stop();
    hud.hideNow();
    panel.toast(null);
    scr.setApp("");
    if (openedQuery && input.value.startsWith(openedQuery)) input.value = input.value.slice(openedQuery.length);
    scr.panelWin!.showNow();
  }

  /** ↵: "Opened …" for 1.5 s, the panel goes, and 600 ms later ⌘ Space brings it back empty, the field still focused. */
  function activate() {
    const cur = panel.current();
    if (!cur) return;
    if (cur.kind === "answer") {
      panel.toast(d.panel.copied);
      clearTimeout(reopen);
      reopen = window.setTimeout(() => panel.toast(null), 1500);
      return;
    }
    const name = cur.name;
    panel.toast(d.panel.opened.replace("{name}", name));
    scr.setApp(name);
    clearTimeout(reopen);
    reopening = true;
    openedQuery = input.value;
    s.run(async (sc) => {
      await sc.at(1500);
      panel.toast(null);
      await sc.at(scr.panelWin!.hide(sc));
      // Gone: empty the field now, so letters typed from here on are a new search.
      openedQuery = "";
      input.value = "";
      panel.setQuery("");
      await sc.at(2100);
      hud.press(sc, ["⌘", "Space"]);
      await sc.at(2200);
      reopening = false;
      scr.setApp("");
      scr.panelWin!.show(sc);
      if (playing && document.activeElement !== input) input.focus({ preventScroll: true });
    });
  }

  tryBtn.hidden = !fineMq.matches;
  tryBtn.addEventListener("click", () => enterPlay());
  stage.addEventListener("pointerdown", (e) => {
    if (!canPlay()) return;
    if (!playing) {
      e.preventDefault();
      enterPlay();
      return;
    }
    // Keep the focus in the field; a click on a row selects it.
    e.preventDefault();
    bumpIdle();
    if (reopening) return;
    const i = panel.rowIndex(e.target);
    if (i >= 0) panel.select(i);
  });
  stage.addEventListener("dblclick", (e) => {
    if (!playing) return;
    if (panel.rowIndex(e.target) >= 0) activate();
  });
  // Phones: a tap on the picture pauses (6).
  stage.addEventListener("click", () => {
    if (m === "phone") setPaused(!holds.has("paused"));
  });
  for (const el of [stage, tryBtn]) {
    el.addEventListener("pointerenter", () => (pointerIn = true));
    el.addEventListener("pointerleave", () => (pointerIn = false));
  }
  // Typing a letter with the pointer over the picture starts playing with that letter.
  document.addEventListener("keydown", (e) => {
    if (playing || !pointerIn || e.metaKey || e.ctrlKey || e.altKey || e.key.length !== 1 || e.isComposing) return;
    const t = e.target as HTMLElement;
    if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
    if (!canPlay()) return;
    e.preventDefault();
    enterPlay(e.key === " " ? "" : e.key);
  });

  let composing = false;
  input.addEventListener("compositionstart", () => {
    composing = true;
    cancelReopen();
  });
  input.addEventListener("compositionend", () => {
    composing = false;
    panel.setQuery(input.value);
    bumpIdle();
  });
  input.addEventListener("input", (e) => {
    bumpIdle();
    cancelReopen();
    if (composing || (e as InputEvent).isComposing) return;
    panel.setQuery(input.value);
  });
  input.addEventListener("keydown", (e) => {
    bumpIdle();
    if (e.isComposing || composing || e.keyCode === 229) return;
    // While the panel is away after ↵, only typing (input above) and esc count.
    if (reopening && e.key !== "Escape") {
      if (e.key === "Enter" || e.key === "ArrowDown" || e.key === "ArrowUp") e.preventDefault();
      return;
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      panel.move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      activate();
    } else if (e.key === "Escape") {
      e.preventDefault();
      if (reopening) exitPlay();
      else if (input.value) {
        input.value = "";
        panel.setQuery("");
      } else exitPlay();
    }
  });
  input.addEventListener("blur", () => {
    // Focus left the picture (a click elsewhere, Tab away).
    setTimeout(() => {
      if (playing && document.activeElement !== input) exitPlay();
    }, 0);
  });

  // ---- start
  const relayout = () => {
    const before = m;
    measure();
    onScroll();
    if (before !== m) {
      if (playing && !canPlay()) exitPlay(false);
      s.stop();
      scr.clear();
      hud.hideNow();
      leaveSteps();
      if (m !== "desktop") hold("zoom", false);
      p = 0;
      onScroll();
      if (stepIdx < 0) startLoop(seg, 0);
    }
  };
  measure();
  onScroll();
  if (stepIdx < 0 && !(m === "desktop" && p > 0)) startLoop(0, 0);
  else if (m === "desktop" && p > 0 && stepIdx < 0) {
    // Loaded scrolled part-way into the zoom: the first segment's still, paused.
    hold("zoom", true);
    heroStill(ctx, 0);
  }
  let rz = 0;
  addEventListener("resize", () => {
    cancelAnimationFrame(rz);
    rz = requestAnimationFrame(relayout);
  });
  for (const q of [desktopMq, phoneMq, reduceMq, fineMq]) q.addEventListener("change", () => {
    tryBtn.hidden = !fineMq.matches;
    relayout();
  });
  document.fonts?.ready.then(() => measure());

  // After load: the frames of segments 2 and 3 and of 03 (15).
  const warm = () => {
    scr.term!.load();
    scr.clip!.load();
    scr.notes!.load();
  };
  if (document.readyState === "complete") warm();
  else addEventListener("load", warm, { once: true });

  // Debug hooks for the checks.
  (window as unknown as { __hero: unknown }).__hero = { scene: s, jump, enterPlay, exitPlay, get p() { return p; }, get seg() { return seg; } };
}

// ------------------------------------------------------------ §7 features

function featureScenes(d: Data) {
  const stages = [...document.querySelectorAll<HTMLElement>(".fstage[data-feature]")];
  if (!stages.length) return;
  const defs = features(d.lang);
  interface F {
    el: HTMLElement;
    id: FeatureId;
    scr: Screen;
    s: Scene;
    ctx: Ctx;
    done: boolean;
    started: boolean;
  }
  const list: F[] = stages.map((el) => {
    const id = el.dataset.feature as FeatureId;
    const def = defs[id];
    const needsPanel = def.main === "panel";
    const scr = new Screen(el, {
      panel: needsPanel ? { kit: d, text: d.panel, lang: d.lang } : undefined,
      term: def.frames.term,
      clip: def.frames.clip,
      notes: def.frames.notes,
      img: d.img,
    });
    const s = new Scene(`feature:${id}`);
    const hud = new Hud(el, (sc) => scr.mouse.hide(sc));
    const ctx: Ctx = { s, scr, hud, lang: d.lang, typed: d.hero.typed, menuApp: d.hero.menu_app };
    if (id === "notes") {
      // 4.4: the note window at its default spot, centered.
      scr.notes!.place(SCREEN_W / 2 - 280, SCREEN_H / 2 - 220);
    }
    return { el, id, scr, s, ctx, done: false, started: false };
  });

  const reduce = () => reduceMq.matches;

  function place(f: F) {
    const def = defs[f.id];
    const w = f.el.clientWidth, h = f.el.clientHeight;
    const k = w / 1100;
    let c: [number, number];
    if (def.main === "notes") c = [SCREEN_W / 2, SCREEN_H / 2];
    else c = center(def.main, HOME[def.main]);
    f.scr.el.style.transform = `translate(${w / 2 - c[0] * k}px, ${h * 0.46 - c[1] * k}px) scale(${k})`;
  }

  function still(f: F) {
    f.s.stop();
    f.ctx.hud.hideNow();
    defs[f.id].still(f.ctx);
    f.done = true;
  }

  function play(f: F) {
    for (const o of list) if (o !== f && o.started && !o.done) still(o);
    if (reduce()) return still(f);
    f.started = true;
    f.done = false;
    defs[f.id].init(f.ctx);
    f.s.run(async () => {
      try {
        await defs[f.id].run(f.ctx);
      } catch (e) {
        if (e instanceof Skip) defs[f.id].still(f.ctx);
        else if (!(e instanceof Abort)) throw e;
      }
    }).then((ok) => {
      if (ok) f.done = true;
    });
  }

  for (const f of list) {
    place(f);
    if (reduce()) still(f);
    else defs[f.id].init(f.ctx);
  }
  addEventListener("resize", () => list.forEach(place));

  // One screen ahead: load the frames (15).
  const pre = new IntersectionObserver(
    (es) => {
      for (const e of es) {
        if (!e.isIntersecting) continue;
        const f = list.find((x) => x.el === e.target)!;
        f.scr.wins.forEach((w) => w.load());
        f.scr.panel?.warm();
        pre.unobserve(e.target);
      }
    },
    { rootMargin: "100% 0px 100% 0px" },
  );
  // 40 % in view: play once from the start. Fully out: ready to play again.
  const io = new IntersectionObserver(
    (es) => {
      for (const e of es) {
        const f = list.find((x) => x.el === e.target)!;
        if (e.intersectionRatio >= 0.4 && !f.started) play(f);
        else if (!e.isIntersecting && f.started) {
          f.s.stop();
          f.started = false;
          f.done = false;
          if (reduce()) still(f);
          else {
            f.ctx.hud.hideNow();
            defs[f.id].init(f.ctx);
          }
        }
        // Only what's in view runs.
        if (e.isIntersecting) f.s.resume();
        else f.s.pause();
      }
    },
    { threshold: [0, 0.4] },
  );
  for (const f of list) {
    pre.observe(f.el);
    io.observe(f.el);
  }
  document.addEventListener("visibilitychange", () => {
    for (const f of list) {
      if (document.hidden) f.s.pause();
      else if (f.started) f.s.resume();
    }
  });
  reduceMq.addEventListener("change", () => list.forEach((f) => (reduce() ? still(f) : undefined)));
  (window as unknown as { __features: unknown }).__features = list;
  void linear;
}

// ------------------------------------------------------------------ start

if (data && debugPanel) panelPage(data, debugPanel);
else if (data) {
  navPill();
  hero(data);
  featureScenes(data);
}
