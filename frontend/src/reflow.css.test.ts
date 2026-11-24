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

// #168 review fixes. A canvas that is 1600 wide AND 1000 tall: a window that is
// wide but short (1920x950, 1600x900) must reflow, so every query that turns the
// canvas on needs the height condition too.
describe('the 1600 canvas needs a 1000-tall window too (#168 review fix 1)', () => {
  const files = ['app.css', 'App.svelte', 'Tiles.svelte', 'History.svelte', 'Events.svelte', 'CanaryPage.svelte', 'lib/band/Band.svelte', 'lib/band/CanaryLine.svelte']
  for (const f of files) {
    it(`${f}: every min-width: 1600px query also says min-height: 1000px`, () => {
      const src = readFileSync(join(SRC, f), 'utf8')
      const queries = [...src.matchAll(/@media([^{]*)\{/g)].map((m) => m[1]).filter((q) => /min-width:\s*1600px/.test(q))
      for (const q of queries) expect(q, q).toMatch(/min-height:\s*1000px/)
    })
  }
})

// Review fix 5: App.svelte's about-sheet backdrop was a bare `.dim` rule
// (position: absolute; inset: 0), which also matched the strip's "no data yet"
// and "mail off" text and laid it over the range chips.
describe('nothing in the status strip matches the about sheet backdrop rule (#168 review fix 5)', () => {
  it('no bare .dim rule positions anything', () => {
    const rs = rules(styleOf('App.svelte'))
    const bare = rs.filter((r) => r.selector === '.dim' && /position:|inset:/.test(r.body))
    expect(bare).toEqual([])
  })
  it('the strip text items are not absolutely positioned', () => {
    const rs = rules(styleOf('App.svelte'))
    for (const sel of ['.status .dim', '.status span']) expect(lastValue(rs, sel, 'position') ?? 'static').not.toMatch(/absolute|fixed/)
  })
})
