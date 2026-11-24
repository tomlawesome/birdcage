// #168 S1 (ADR-0018): below 1600x1000 the page is a fluid column and the
// window scrolls. jsdom does no layout, so this reads the stylesheets as
// text and asserts the structure that makes flow possible; the real
// geometry (no clipping, no overlap, no horizontal scrollbar) is checked
// in a browser by scripts/reflow-check.mjs (`npm run check:reflow`).
//
// A rule inside an @media block that only applies at 1600 wide or more
// (min-width >= 1600px) is allowed to keep today's fixed canvas: "at
// 1600x1000 and above the page looks as it does today". Everything
// else -- the base rules and any narrower query -- must flow.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const SRC = join(__dirname)

interface Rule {
  selector: string
  body: string
}

/** Removes comments, and @media blocks that only apply at >= 1600px wide. */
function baseCss(css: string): string {
  let s = css.replace(/\/\*[\s\S]*?\*\//g, '')
  for (;;) {
    const m = /@media([^{]*)\{/.exec(s)
    if (!m) return s
    let depth = 1
    let i = m.index + m[0].length
    while (i < s.length && depth > 0) {
      if (s[i] === '{') depth++
      else if (s[i] === '}') depth--
      i++
    }
    const query = m[1]
    const wide = /min-width:\s*(\d+)px/.exec(query)
    const onlyWide = !!wide && Number(wide[1]) >= 1600
    // Inner rules of any other @media stay in play (they apply at some
    // narrower width): unwrap them rather than drop them.
    const inner = s.slice(m.index + m[0].length, i - 1)
    s = s.slice(0, m.index) + (onlyWide ? '' : inner) + s.slice(i)
  }
}

function rules(css: string): Rule[] {
  const out: Rule[] = []
  const re = /([^{}]+)\{([^{}]*)\}/g
  let m: RegExpExecArray | null
  while ((m = re.exec(baseCss(css)))) {
    for (const sel of m[1].split(',')) out.push({ selector: sel.trim().replace(/\s+/g, ' '), body: m[2] })
  }
  return out
}

function styleOf(svelteFile: string): string {
  const src = readFileSync(join(SRC, svelteFile), 'utf8')
  return [...src.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)].map((m) => m[1]).join('\n')
}

/** The value the cascade ends on for `prop` in the narrow-window rules (later rule wins). */
function lastValue(rs: Rule[], selector: string, prop: string): string | undefined {
  let v: string | undefined
  for (const r of rs) {
    if (r.selector !== selector) continue
    const m = new RegExp(`(?:^|[;\\s])${prop}:\\s*([^;]+)`).exec(r.body)
    if (m) v = m[1].trim()
  }
  return v
}

function declares(rs: Rule[], selector: string, prop: RegExp): boolean {
  return rs.some((r) => r.selector === selector && prop.test(r.body))
}

describe('the document scrolls below 1600x1000 (#168 S1)', () => {
  const rs = rules(readFileSync(join(SRC, 'app.css'), 'utf8'))

  for (const sel of ['html', 'body', '#app']) {
    it(`${sel} does not clip overflow`, () => {
      expect(declares(rs, sel, /overflow(-x|-y)?:\s*hidden/)).toBe(false)
    })
    it(`${sel} is not pinned to the viewport height`, () => {
      expect(declares(rs, sel, /(^|[;\s])height:\s*(100%|100vh|100dvh)/)).toBe(false)
    })
  }
})

describe('the page is a flow, not a 1600x1000 canvas, below 1600 wide (#168 S1)', () => {
  const cases: Array<[string, string[]]> = [
    ['App.svelte', ['.hero', '.sub', '.grp', '.foot']],
    ['Tiles.svelte', ['.tiles']],
    ['History.svelte', ['.history']],
    ['Events.svelte', ['.grp', '.row', '.legend', '.quiet-line']],
    ['CanaryPage.svelte', ['.col', '.ledger', '.thread-col', '.facts-col', '.scan-col', '.grp', '.hero', '.sub', '.legend']],
  ]
  for (const [file, selectors] of cases) {
    const rs = rules(styleOf(file))
    for (const sel of selectors) {
      it(`${file}: ${sel} is not absolutely positioned`, () => {
        expect(lastValue(rs, sel, 'position') ?? 'static').not.toMatch(/absolute|fixed/)
      })
    }
  }

  it('the app shell has no fixed pixel width that forces a horizontal scrollbar', () => {
    const rs = [...rules(styleOf('App.svelte')), ...rules(styleOf('Tiles.svelte')), ...rules(styleOf('History.svelte'))]
    for (const sel of ['.scene', 'main', '.tiles', '.history']) {
      expect(declares(rs, sel, /(^|[;\s])(min-)?width:\s*\d{4,}px/), sel).toBe(false)
    }
  })

  it('tiles wrap to two columns below 1600 wide', () => {
    // The columns the cascade ends on for a narrow window must not be four.
    const cols = lastValue(rules(styleOf('Tiles.svelte')), '.tiles', 'grid-template-columns') ?? ''
    expect(cols).not.toMatch(/repeat\(\s*4\s*,/)
  })
})
