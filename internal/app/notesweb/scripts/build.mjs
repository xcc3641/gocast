// Builds the notes editor into dist/, which Go embeds (internal/app/notepage.go):
// one script and one style sheet, minified, with nothing loaded later and
// nothing from the network. Run from internal/app/notesweb: npm run build.
// After Liubai's scripts/build.mjs (MIT, Copyright (c) 2026 echoVic).
import { build } from 'esbuild'
import { mkdir, copyFile, rm, readFile, writeFile } from 'node:fs/promises'

await rm('dist', { recursive: true, force: true })
await mkdir('dist', { recursive: true })
const js = await build({
  entryPoints: ['src/main.ts'],
  bundle: true,
  format: 'esm',
  target: ['safari16'],
  outfile: 'dist/editor.js',
  minify: true,
  legalComments: 'eof',
  metafile: true,
})
await build({ entryPoints: ['src/editor.css'], bundle: true, outfile: 'dist/editor.css', minify: true })
await copyFile('src/index.html', 'dist/index.html')
// bundled.json lists the packages in the script, with their versions and
// licenses: scripts/gen-third-party-notices.go reads it.
const names = new Set()
for (const out of Object.values(js.metafile.outputs)) {
  for (const [file, input] of Object.entries(out.inputs)) {
    const m = file.match(/node_modules\/((?:@[^/]+\/)?[^/]+)\//)
    if (m && input.bytesInOutput > 0) names.add(m[1])
  }
}
const bundled = []
for (const name of [...names].sort()) {
  const pkg = JSON.parse(await readFile(`node_modules/${name}/package.json`, 'utf8'))
  bundled.push({ name, version: pkg.version, license: pkg.license })
}
await writeFile('bundled.json', JSON.stringify(bundled, null, 2) + '\n')
const bytes = Object.values(js.metafile.outputs).reduce((n, o) => n + o.bytes, 0)
console.log(`dist/editor.js: ${(bytes / 1024).toFixed(1)} KB`)
