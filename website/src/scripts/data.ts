// The data Landing.astro hands the page in <script type="application/json" id="gc-data">.

import type { Kit, PanelText } from "./panel";
import type { Lang } from "./search";

export interface Data extends Kit {
  lang: Lang;
  panel: PanelText;
  hero: {
    try: string;
    try_typing: string;
    pause: string;
    play: string;
    alts: string[];
    typed: string;
    menu_app: string;
    clock: string;
  };
}

export function readData(): Data | null {
  const el = document.getElementById("gc-data");
  if (!el?.textContent) return null;
  try {
    return JSON.parse(el.textContent) as Data;
  } catch {
    return null;
  }
}
