// What every page does: the nav's line, copy buttons, FAQ links that open
// their answer, and the reveal-on-scroll (design §3, §4, §9, §10).

document.documentElement.classList.add("js");

const reduce = matchMedia("(prefers-reduced-motion: reduce)");

// §4: a hairline under the nav once the page has scrolled 8 px.
const nav = document.getElementById("nav");
if (nav) {
  let lined = false;
  const check = () => {
    const on = scrollY > 8;
    if (on !== lined) nav.classList.toggle("lined", (lined = on));
  };
  addEventListener("scroll", check, { passive: true });
  check();
}

// §9, §11: copy buttons. The label (or icon) shows "Copied" for 2 s and
// a live region reads it out.
const live = (() => {
  let el = document.getElementById("live");
  if (!el) {
    el = document.createElement("p");
    el.className = "sr";
    el.setAttribute("aria-live", "polite");
    document.body.append(el);
  }
  return el;
})();

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // Older Safari, or no permission: the old select-and-copy way.
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.className = "sr";
    document.body.append(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {}
    ta.remove();
    return ok;
  }
}

for (const btn of document.querySelectorAll<HTMLButtonElement>("button[data-copy]")) {
  let timer = 0;
  btn.addEventListener("click", async () => {
    if (!(await copyText(btn.dataset.copy!))) return;
    const label = btn.querySelector("span");
    const done = btn.dataset.done ?? (document.documentElement.lang.startsWith("zh") ? "已拷贝" : "Copied");
    btn.classList.add("done");
    if (label && btn.dataset.done) label.textContent = done;
    live.textContent = "";
    requestAnimationFrame(() => (live.textContent = done));
    clearTimeout(timer);
    timer = window.setTimeout(() => {
      btn.classList.remove("done");
      if (label && btn.dataset.label) label.textContent = btn.dataset.label;
    }, 2000);
  });
}

// §10: #faq-… opens that answer.
function openFromHash() {
  const id = decodeURIComponent(location.hash.slice(1));
  if (!id) return;
  const el = document.getElementById(id);
  if (el instanceof HTMLDetailsElement && !el.open) {
    el.open = true;
    el.scrollIntoView();
  }
}
addEventListener("hashchange", openFromHash);
openFromHash();

// §3: titles, rows and cards rise into place once, 15 % in view, 80 ms apart
// within a group. Only for what starts below the fold, and never with
// reduced motion.
if (!reduce.matches && "IntersectionObserver" in window) {
  const els = [...document.querySelectorAll<HTMLElement>(".rv")].filter((el) => el.getBoundingClientRect().top > innerHeight);
  const io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        const el = e.target as HTMLElement;
        io.unobserve(el);
        el.classList.add("rv-go");
        el.classList.remove("rv-pre");
        el.addEventListener("transitionend", () => el.classList.remove("rv-go"), { once: true });
      }
    },
    { threshold: 0.15 },
  );
  for (const el of els) {
    const group = el.parentElement ? [...el.parentElement.children].filter((c) => c.classList.contains("rv")) : [el];
    const i = group.indexOf(el);
    if (i > 0) el.style.setProperty("--d", `${i * 80}ms`);
    el.classList.add("rv-pre");
    io.observe(el);
  }
}
