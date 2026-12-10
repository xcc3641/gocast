// Turns the screenshots and Colo's panel kit into the WebP files the site uses.
// Run by hand on a Mac (needs sips, cwebp and ImageMagick's magick), then commit
// src/assets/gen/. The build itself never runs this: Cloudflare only bundles
// what is committed, and Vite gives every file a hashed name.
//
//   npm run images                      # screenshots from /private/tmp/sitecap/out
//   GOCAST_SHOTS=/path/to/pngs npm run images
//
// Inputs
// - Screenshots (2x PNG, Display P3), from $GOCAST_SHOTS: b1 b2 b3 b5 b6 (shared),
//   c1-c3, n0 n1 d1 d2 and, once it exists, d1b, each as -zh and -en.
//   A missing screenshot keeps the WebP already in src/assets/gen; a missing d1b
//   simply isn't used (the notes scene falls back to d1).
// - assets-src/kit: the panel parts Colo cut from the screenshots (committed).
// - assets-src/icons: the 40 search-result icons, 52 px app icons and 44 px
//   Gocast/system/window squares (committed). They become one sprite.
//   App icons: NSWorkspace iconForFile: drawn at 52 px into an sRGB bitmap
//   (the app's own Shell.FileIcon path). Squares: the app's actionSquare /
//   symbolSquare drawn by MyGo's offscreen tester, light, 2x, transparent,
//   cropped to the 22 pt square. Each was checked against the row crops in
//   a1/a3/f1/f2 (max 2 levels off after sRGB → P3).
//
// Output (src/assets/gen/)
// - <frame>.webp: screenshots converted to sRGB, quality 82 (75 if the file
//   would be over 250 KB), alpha kept, 2x.
// - kit-<part>.webp: panel parts, sRGB, lossless (they must line up with the
//   screenshots pixel for pixel).
// - icons.webp: the icon sprite, lossless.
// - manifest.json: sizes of everything, the sprite map and which frames exist.

import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const SHOTS = process.env.GOCAST_SHOTS || "/private/tmp/sitecap/out";
const KIT = join(root, "assets-src/kit");
const ICONS = join(root, "assets-src/icons");
const OUT = join(root, "src/assets/gen");
const P3 = "/System/Library/ColorSync/Profiles/Display P3.icc";
const SRGB = "/System/Library/ColorSync/Profiles/sRGB Profile.icc";
const MAX = 250 * 1024;

mkdirSync(OUT, { recursive: true });
const tmp = mkdtempSync(join(tmpdir(), "gocast-img-"));
const run = (cmd, args) => execFileSync(cmd, args, { stdio: ["ignore", "pipe", "pipe"] }).toString();

function size(png) {
  const out = run("sips", ["-g", "pixelWidth", "-g", "pixelHeight", png]);
  return [Number(/pixelWidth: (\d+)/.exec(out)[1]), Number(/pixelHeight: (\d+)/.exec(out)[1])];
}

/** P3 (embedded, or assumed when `assumeP3`) → sRGB PNG in tmp. */
function toSRGB(src, assumeP3) {
  const dst = join(tmp, basename(src));
  if (assumeP3) {
    // The kit parts carry the capturing display's profile or none at all, but
    // their numbers are the screenshots' Display P3 numbers: say so first.
    run("sips", ["-e", P3, src, "--out", dst]);
    run("sips", ["-m", SRGB, dst]);
  } else {
    run("sips", ["-m", SRGB, src, "--out", dst]);
  }
  return dst;
}

function webpLossy(png, out) {
  for (const q of [82, 75]) {
    run("cwebp", ["-quiet", "-q", String(q), "-m", "6", "-sharp_yuv", "-alpha_q", "100", "-metadata", "none", png, "-o", out]);
    if (statSync(out).size <= MAX) return q;
  }
  return 75;
}

function webpLossless(png, out) {
  run("cwebp", ["-quiet", "-lossless", "-z", "9", "-exact", "-metadata", "none", png, "-o", out]);
}

const manifestPath = join(OUT, "manifest.json");
const manifest = existsSync(manifestPath) ? JSON.parse(readFileSync(manifestPath, "utf8")) : {};
manifest.frames ??= {};
manifest.kit = {};

// 1. Screenshots.
const FRAMES = ["b1", "b2", "b3", "b5", "b6"];
for (const f of ["c1", "c2", "c3", "n0", "n1", "d1", "d1b", "d2"]) FRAMES.push(`${f}-zh`, `${f}-en`);
for (const name of FRAMES) {
  const src = join(SHOTS, `${name}.png`);
  const out = join(OUT, `${name}.webp`);
  if (!existsSync(src)) {
    if (existsSync(out)) console.log(`keep   ${name} (no new PNG in ${SHOTS})`);
    else console.log(`skip   ${name} (not shot yet)`);
    continue;
  }
  const [w, h] = size(src);
  const q = webpLossy(toSRGB(src, false), out);
  manifest.frames[name] = { w, h, q, bytes: statSync(out).size };
  console.log(`frame  ${name} ${w}×${h} q${q} ${(statSync(out).size / 1024).toFixed(0)} KB`);
}
// Drop entries whose file is gone.
for (const name of Object.keys(manifest.frames)) {
  if (!existsSync(join(OUT, `${name}.webp`))) delete manifest.frames[name];
}

// 2. Panel kit.
for (const file of readdirSync(KIT).filter((f) => f.endsWith(".png")).sort()) {
  const name = `kit-${file.replace(/\.png$/, "")}`;
  const src = join(KIT, file);
  const [w, h] = size(src);
  webpLossless(toSRGB(src, true), join(OUT, `${name}.webp`));
  manifest.kit[file.replace(/\.png$/, "")] = { w, h, bytes: statSync(join(OUT, `${name}.webp`)).size };
  console.log(`kit    ${name} ${w}×${h} ${(statSync(join(OUT, `${name}.webp`)).size / 1024).toFixed(1)} KB`);
}

// 3. Icon sprite: one 56 px cell per icon, in one row, icon at the cell's top left.
const CELL = 56;
const icons = readdirSync(ICONS).filter((f) => f.endsWith(".png")).sort();
const args = ["-size", `${CELL * icons.length}x${CELL}`, "xc:none"];
manifest.sprite = { cell: CELL, w: CELL * icons.length, h: CELL, icons: {} };
icons.forEach((file, i) => {
  const [w] = size(join(ICONS, file));
  args.push(join(ICONS, file), "-geometry", `+${i * CELL}+0`, "-composite");
  manifest.sprite.icons[file.replace(/\.png$/, "")] = { x: i * CELL, px: w };
});
const spritePng = join(tmp, "icons.png");
run("magick", [...args, "-strip", `PNG32:${spritePng}`]);
webpLossless(spritePng, join(OUT, "icons.webp"));
manifest.sprite.bytes = statSync(join(OUT, "icons.webp")).size;
console.log(`sprite icons.webp ${icons.length} icons ${(manifest.sprite.bytes / 1024).toFixed(1)} KB`);

writeFileSync(manifestPath, JSON.stringify(manifest, null, 1) + "\n");
rmSync(tmp, { recursive: true, force: true });
console.log(`wrote ${manifestPath}`);
