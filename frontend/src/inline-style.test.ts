// The page policy refuses inline styles: a `style` attribute, or a <style>
// element, in the markup a component produces is dropped by the browser.
// jsdom enforces no policy, so this compiles every component and looks for
// those two things in the generated JavaScript. Use `style:prop` or a class
// instead. Component CSS (<style> in a .svelte file) is extracted by the
// compiler and does not appear in the JavaScript, so it is fine.
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { compile } from 'svelte/compiler'
import { describe, expect, it } from 'vitest'

const SRC = __dirname

// A start tag with a `style` attribute (quoted values may hold `>`), or a
// <style> element.
const INLINE_STYLE =
  /<[a-zA-Z](?:"[^"]*"|'[^']*'|[^<>"'])*?\sstyle\s*=|<style[\s>]/

function svelteFiles(dir: string): string[] {
  const out: string[] = []
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) out.push(...svelteFiles(p))
    else if (e.name.endsWith('.svelte')) out.push(p)
  }
  return out.sort()
}

function offending(source: string, filename: string): string | null {
  const js = compile(source, { generate: 'client', filename }).js.code
  const m = INLINE_STYLE.exec(js)
  if (!m) return null
  const start = Math.max(0, m.index - 20)
  return js.slice(start, m.index + m[0].length + 60)
}

const files = svelteFiles(SRC)

describe('no inline style in compiled components', () => {
  it('walks the components', () => {
    const names = files.map((f) => f.split('/').pop())
    expect(names).toContain('CanaryPage.svelte')
    expect(names).toContain('Events.svelte')
  })

  for (const file of files) {
    const rel = relative(SRC, file)
    it(rel, () => {
      const hit = offending(readFileSync(file, 'utf8'), file)
      expect(
        hit,
        `${rel} puts an inline style in its markup, which the page policy blocks: ${hit}. Use style:prop or a class.`,
      ).toBeNull()
    })
  }
})

describe('the detector can see', () => {
  const cases: [string, string, boolean][] = [
    ['double-quoted attribute', '<i style="background:red"></i>', true],
    ['single-quoted attribute', "<i style='background:red'></i>", true],
    ['svg element', '<svg><rect style="fill:red" /></svg>', true],
    [
      'attribute value holding >',
      '<i title="a>b" style="background:red"></i>',
      true,
    ],
    ['style: directive', '<i style:background="red"></i>', false],
    [
      'dynamic style: directive',
      '<script>let n = $state(1)</script><i style="top:{n}px"></i>',
      false,
    ],
    ['component CSS', '<p>x</p><style>p{color:red}</style>', false],
  ]
  for (const [name, src, flagged] of cases) {
    it(`${flagged ? 'flags' : 'passes'}: ${name}`, () => {
      expect(offending(src, 'Snippet.svelte') !== null).toBe(flagged)
    })
  }
})
