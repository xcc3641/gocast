// What the web-drawn search panel can find (Camo's copy 12.3), how it ranks
// (Colo's spec 5.8) and the little calculator behind the answer card.

export type Lang = "zh" | "en";
export type Kind = "app" | "gocast" | "system" | "window";

export interface Item {
  zh: string;
  en: string;
  /** Full pinyin and initials, when the name has them. */
  py?: string;
  ini?: string;
  alias?: string[];
  kind: Kind;
  /** File name in the icon sprite. */
  icon: string;
}

export const ITEMS: Item[] = [
  { zh: "日历", en: "Calendar", py: "rili", ini: "rl", kind: "app", icon: "calendar" },
  { zh: "备忘录", en: "Notes", py: "beiwanglu", ini: "bwl", kind: "app", icon: "notes-app" },
  { zh: "访达", en: "Finder", py: "fangda", ini: "fd", kind: "app", icon: "finder" },
  { zh: "终端", en: "Terminal", py: "zhongduan", ini: "zd", kind: "app", icon: "terminal" },
  { zh: "系统设置", en: "System Settings", py: "xitongshezhi", ini: "xtsz", kind: "app", icon: "system-settings" },
  { zh: "计算器", en: "Calculator", py: "jisuanqi", ini: "jsq", kind: "app", icon: "calculator" },
  { zh: "邮件", en: "Mail", py: "youjian", ini: "yj", kind: "app", icon: "mail" },
  { zh: "地图", en: "Maps", py: "ditu", ini: "dt", kind: "app", icon: "maps" },
  { zh: "照片", en: "Photos", py: "zhaopian", ini: "zp", kind: "app", icon: "photos" },
  { zh: "音乐", en: "Music", py: "yinyue", ini: "yy", kind: "app", icon: "music" },
  { zh: "提醒事项", en: "Reminders", py: "tixingshixiang", ini: "txsx", kind: "app", icon: "reminders" },
  { zh: "预览", en: "Preview", py: "yulan", ini: "yl", kind: "app", icon: "preview" },
  { zh: "Safari浏览器", en: "Safari", alias: ["liulanqi"], kind: "app", icon: "safari" },
  { zh: "文本编辑", en: "TextEdit", py: "wenbenbianji", ini: "wbbj", kind: "app", icon: "textedit" },
  { zh: "活动监视器", en: "Activity Monitor", py: "huodongjianshiqi", ini: "hdjsq", kind: "app", icon: "activity-monitor" },
  { zh: "剪贴板历史", en: "Clipboard History", py: "jiantiebanlishi", ini: "jtbls", alias: ["剪切板"], kind: "gocast", icon: "clipboard-history" },
  { zh: "打开悬浮终端", en: "Open Floating Terminal", py: "xuanfuzhongduan", ini: "xfzd", alias: ["terminal"], kind: "gocast", icon: "open-floating-terminal" },
  { zh: "笔记", en: "Notes", py: "biji", ini: "bj", alias: ["便签"], kind: "gocast", icon: "notes" },
  { zh: "新建笔记", en: "New Note", py: "xinjianbiji", ini: "xjbj", kind: "gocast", icon: "new-note" },
  { zh: "设置…", en: "Settings…", py: "shezhi", ini: "sz", kind: "gocast", icon: "settings" },
  { zh: "锁定屏幕", en: "Lock Screen", py: "suodingpingmu", ini: "sdpm", alias: ["锁屏", "lock"], kind: "system", icon: "lock-screen" },
  { zh: "保持唤醒", en: "Keep Awake", py: "baochihuanxing", ini: "bchx", alias: ["唤醒", "awake", "coffee"], kind: "system", icon: "keep-awake" },
  { zh: "切换浅色或深色外观", en: "Toggle Appearance", alias: ["深色模式", "dark mode"], kind: "system", icon: "toggle-appearance" },
  { zh: "左半屏", en: "Left Half", py: "zuobanping", ini: "zbp", kind: "window", icon: "left-half" },
  { zh: "右半屏", en: "Right Half", py: "youbanping", ini: "ybp", kind: "window", icon: "right-half" },
  { zh: "最大化", en: "Maximize", py: "zuidahua", ini: "zdh", kind: "window", icon: "maximize" },
];

/** The suggestions with an empty search field: a1, in a1's order (frames.json). */
export const SUGGESTED: Item[] = [
  ITEMS[12], // Safari
  ITEMS[2], // Finder
  ITEMS[0], // Calendar
  ITEMS[1], // Notes (the app)
  ITEMS[6], // Mail
  ITEMS[4], // System Settings
  ITEMS[9], // Music
  ITEMS[15], // Clipboard History
  ITEMS[17], // Notes (Gocast)
  ITEMS[16], // Open Floating Terminal
];

/**
 * Rows that only appear in the three pinned results below (design v1.4, 5.8):
 * the app's fuzzy match finds them, the 12.3 table doesn't. Names are the
 * app's own (macOS app names, Gocast's locales).
 */
const X = {
  voiceover: { zh: "旁白实用工具", en: "VoiceOver Utility", kind: "app", icon: "voiceover-utility" },
  colorsync: { zh: "色彩同步实用工具", en: "ColorSync Utility", kind: "app", icon: "colorsync-utility" },
  airport: { zh: "AirPort实用工具", en: "AirPort Utility", kind: "app", icon: "airport-utility" },
  midi: { zh: "音频 MIDI 设置", en: "Audio MIDI Setup", kind: "app", icon: "audio-midi-setup" },
  sleepDisplays: { zh: "关闭显示器", en: "Sleep Displays", kind: "system", icon: "sleep-displays" },
  shutDown: { zh: "关机", en: "Shut Down", kind: "system", icon: "shut-down" },
  showDesktop: { zh: "显示桌面", en: "Show Desktop", kind: "system", icon: "show-desktop" },
  reasonable: { zh: "合适大小", en: "Reasonable Size", kind: "window", icon: "reasonable-size" },
  passwords: { zh: "密码", en: "Passwords", kind: "app", icon: "passwords" },
  scriptEditor: { zh: "脚本编辑器", en: "Script Editor", kind: "app", icon: "script-editor" },
  leftThird: { zh: "左三分之一", en: "Left Third", kind: "window", icon: "left-third" },
  leftTwoThirds: { zh: "左三分之二", en: "Left Two Thirds", kind: "window", icon: "left-two-thirds" },
  topLeft: { zh: "左上四分之一", en: "Top Left Quarter", kind: "window", icon: "top-left" },
  bottomLeft: { zh: "左下四分之一", en: "Bottom Left Quarter", kind: "window", icon: "bottom-left" },
} satisfies Record<string, Item>;

/**
 * The three words the scripts type in full, pinned to what the app's
 * screenshots show (a3-zh, f2-zh, f1-en). Only the whole word: while it is
 * still being typed, search() ranks the table as usual.
 */
export const PINNED: Record<Lang, Record<string, Item[]>> = {
  zh: {
    rili: [ITEMS[0], X.voiceover, X.colorsync, X.airport],
    sd: [ITEMS[20], ITEMS[4], X.midi, X.sleepDisplays, X.shutDown, X.showDesktop, X.reasonable, ITEMS[17], X.passwords, X.scriptEditor],
  },
  en: {
    left: [ITEMS[23], X.leftThird, X.leftTwoThirds, X.topLeft, X.bottomLeft],
  },
};

export const KIND_LABEL: Record<Lang, Record<Kind, string>> = {
  zh: { app: "应用", gocast: "Gocast", system: "系统", window: "窗口" },
  en: { app: "App", gocast: "Gocast", system: "System", window: "Window" },
};

const norm = (s: string) => s.trim().toLowerCase();

/**
 * Ranks items for a query: the shown name starts with it, then the pinyin
 * initials, then any other keyword, then any keyword containing it; ties keep
 * the table's order.
 */
export function search(query: string, lang: Lang): Item[] {
  const q = norm(query);
  if (!q) return SUGGESTED.slice();
  const pinned = PINNED[lang][q];
  if (pinned) return pinned.slice();
  const tiers: Item[][] = [[], [], [], []];
  for (const it of ITEMS) {
    const shown = norm(it[lang]);
    const ini = it.ini ? [it.ini] : [];
    const others = [it[lang === "zh" ? "en" : "zh"], it.py, ...(it.alias ?? [])].filter(Boolean).map((s) => norm(s as string));
    const all = [shown, ...ini, ...others];
    if (shown.startsWith(q)) tiers[0].push(it);
    else if (ini.some((k) => k.startsWith(q))) tiers[1].push(it);
    else if (others.some((k) => k.startsWith(q))) tiers[2].push(it);
    else if (all.some((k) => k.includes(q))) tiers[3].push(it);
  }
  return tiers.flat();
}

// ---------------------------------------------------------------------------
// Calculator: + - * / × ÷ % ( ) . digits and spaces. A tiny recursive-descent
// parser, no eval.

const MATH_CHARS = /^[0-9+\-*/×÷%().\s]+$/;

/** The input is only digits, operators, brackets and spaces. */
export const looksLikeMath = (s: string) => MATH_CHARS.test(s) && s.trim().length > 0;

type Tok = { t: "num"; v: number } | { t: "op"; v: string };

function tokenize(s: string): Tok[] | null {
  const out: Tok[] = [];
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === " " || c === "\t") { i++; continue; }
    if (/[0-9.]/.test(c)) {
      let j = i;
      while (j < s.length && /[0-9.]/.test(s[j])) j++;
      const text = s.slice(i, j);
      if ((text.match(/\./g) ?? []).length > 1 || text === ".") return null;
      out.push({ t: "num", v: parseFloat(text) });
      i = j;
      continue;
    }
    const op = c === "×" ? "*" : c === "÷" ? "/" : c;
    if ("+-*/%()".includes(op)) { out.push({ t: "op", v: op }); i++; continue; }
    return null;
  }
  return out;
}

/** The value of a complete expression, or null when it isn't one (yet). */
export function evaluate(src: string): number | null {
  const toks = tokenize(src);
  if (!toks || !toks.length) return null;
  let p = 0;
  const peek = () => toks[p];
  const isOp = (v: string) => peek()?.t === "op" && peek()!.v === v;
  function expr(): number {
    let v = term();
    while (isOp("+") || isOp("-")) {
      const op = (toks[p++] as { v: string }).v;
      const r = term();
      v = op === "+" ? v + r : v - r;
    }
    return v;
  }
  function term(): number {
    let v = unary();
    while (isOp("*") || isOp("/")) {
      const op = (toks[p++] as { v: string }).v;
      const r = unary();
      v = op === "*" ? v * r : v / r;
    }
    return v;
  }
  function unary(): number {
    if (isOp("-")) { p++; return -unary(); }
    if (isOp("+")) { p++; return unary(); }
    return postfix();
  }
  function postfix(): number {
    let v = primary();
    while (isOp("%")) { p++; v = v / 100; }
    return v;
  }
  function primary(): number {
    const t = peek();
    if (!t) throw 0;
    if (t.t === "num") { p++; return t.v; }
    if (t.v === "(") {
      p++;
      const v = expr();
      if (!isOp(")")) throw 0;
      p++;
      return v;
    }
    throw 0;
  }
  try {
    const v = expr();
    if (p !== toks.length || !Number.isFinite(v)) return null;
    return v;
  } catch {
    return null;
  }
}

/** Up to 10 significant digits, grouped the page's way. */
export function formatNumber(v: number, lang: Lang): string {
  const r = Number(v.toPrecision(10));
  return r.toLocaleString(lang === "zh" ? "zh-CN" : "en-US", { maximumSignificantDigits: 10 });
}

/** The expression as the card shows it: × and ÷ for * and /. */
export const prettyExpr = (s: string) => s.replace(/\*/g, "×").replace(/\//g, "÷");

/** The one exchange the demo knows (spec 5.8): typed in full, or on its way. */
export const FX = "100 usd in jpy";
export const isFx = (s: string) => norm(s).replace(/\s+/g, " ") === FX;
export const isFxPrefix = (s: string) => {
  const n = s.toLowerCase().replace(/\s+/g, " ").replace(/^\s+/, "");
  return n.length >= 4 && FX.startsWith(n) && n !== FX;
};
