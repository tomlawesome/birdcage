// The held sign-ins and locked accounts, in a real browser (issue #189,
// round 33): live journeys 19, 20 and 21 of the build specification.
// Two contexts of one browser are two profiles, each with its own cookies,
// so a second context is a browser birdcage has never seen on the account.
//
//   19. a viewer signs in from a second profile and is held; the admin
//       sees the pill and strip on that person's row in settings, allows
//       the next sign-in with their own password; the viewer signs in and
//       the pill is gone.
//   21. five wrong passwords for the viewer: within 30 seconds the admin,
//       on the main page, sees the amber band; `people` lands on the row;
//       unlock with the admin's password: the band is gone and the viewer
//       signs in at once.
//   20. the lone admin signs in from a fresh profile and is held; the
//       escape code is read from birdcage's log and typed on the escape
//       screen: signed in.
//
// The order is 19, 20, 21, for birdcage's own limit on an address: every
// browser here comes from one address, and its limit (five unfinished
// attempts a minute) refuses a browser the account does not remember before
// the account is asked. Five wrong passwords fill it, so a stranger's
// sign-in after them (19's second profile, 20's fresh one) would wait out a
// minute; the held attempts of 19 and 20 take only one slot each, and 21's
// guesses wait for those to age instead, while the journey goes on. 20 comes
// before 21 because the escape sign-in clears the admin's own held note (21
// would read a joined line if it did not, and fail on its words). The viewer
// is not an admin, so 20 still has no other admin whose sign-in is enabled.
// 19 needs a viewer who remembers one browser: the first sign-in gives it.
//
// Every secret (passwords, the app secret, every code typed, the recovery
// codes, the one-time code and the escape code) goes through hide() the
// moment it exists and is never printed.
import { randomBytes } from 'node:crypto'
import { escapeCodeFrom, hide, redactSecrets, totpCode } from './signin.mjs'

const VIEWER = 'e2e-viewer'
const step30 = () => Math.floor(Date.now() / 1000 / 30)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const VIEWPORT = { width: 1400, height: 1000 }

/** The time step for the account's next code. gauntlet refuses a step that
 * is not after the last one used and accepts one either side of now, so
 * when the last step is already a step ahead the only thing to do is wait
 * for the clock: the one place these journeys wait on time. */
async function nextStep(account) {
  for (;;) {
    const counter = Math.max(step30(), account.counter + 1)
    if (counter <= step30() + 1) return counter
    await sleep(500)
  }
}

/** Types the account and password on the sign-in screen and presses Enter. */
async function enter(page, name, password) {
  await page.fill('input[placeholder="account"]', name)
  await page.fill('input[placeholder="password"]', password)
  await page.click('button:has-text("Enter")')
}

/** On the code screen: types the account's next authenticator code and
 * continues. Returns the account with that step recorded. */
async function giveCode(page, account) {
  await page.waitForSelector('h1:text-is("Enter your code")', { timeout: 10000 })
  const counter = await nextStep(account)
  await page.fill('input[placeholder="6-digit code"]', hide(totpCode(account.secret, counter)))
  await page.click('button:has-text("Continue")')
  return { ...account, counter }
}

// The names the product gives a browser, in its order (frontend/src/settings/holds.ts,
// browserName): the strip must name the engine actually used, whichever
// BIRDCAGE_BROWSER chose, so the name is read from that page's own user agent.
const BROWSERS = [
  [/\bEdg(e|A|iOS)?\//, 'Edge'],
  [/\b(OPR|Opera)\b/, 'Opera'],
  [/\b(Firefox|FxiOS)\//, 'Firefox'],
  [/\b(Chrome|CriOS)\//, 'Chrome'],
  [/\bSafari\//, 'Safari'],
]
async function browserNameOf(page) {
  const ua = await page.evaluate(() => navigator.userAgent)
  const name = BROWSERS.find(([re]) => re.test(ua))?.[1]
  if (!name) throw new Error('holds: the browser in use has no name the product knows')
  return name
}

const row = (page, name) => page.locator('li[data-row]', { hasText: name })

/** Loads url and returns once the page has read the holds (the admin's
 * GET /api/settings/sign-in-holds, App.svelte's readHolds) and painted what
 * it got, so an absence checked afterwards is not just "not read yet".
 * afterLoad runs between the load and that wait, for anything else the
 * caller needs on the page first. */
async function gotoReadingHolds(page, url, afterLoad = async () => {}) {
  const read = page.waitForResponse((r) => r.url().includes('/api/settings/sign-in-holds') && r.request().method() === 'GET', { timeout: 10000 })
  await page.goto(url)
  await afterLoad()
  const res = await read.catch(() => {
    throw new Error('holds: the page never read /api/settings/sign-in-holds within 10 seconds of loading')
  })
  if (!res.ok()) throw new Error(`holds: reading the holds answered ${res.status()}`)
  await res.finished()
  // Two frames: the page's own update from that answer has been drawn.
  await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))))
}

/** The admin's page on the settings list, read fresh, holds included. */
async function openPeople(page, base) {
  await gotoReadingHolds(page, `${base}/`, async () => {
    await page.locator('main[aria-label="the cage"]').waitFor({ timeout: 10000 })
    await page.goto(`${base}/#/settings`)
    await page.locator('main[aria-label="settings"] li[data-row]').first().waitFor({ timeout: 10000 })
  })
}

/** Opens a verb's panel on a person's row, types the admin's password and
 * presses the panel's own button. */
async function useVerb(page, name, verb, adminPassword, button) {
  await row(page, name).locator(`button[data-verb="${verb}"]`).click()
  await row(page, name).getByLabel('Your password').fill(adminPassword)
  await row(page, name).locator('button.go', { hasText: button }).click()
}

/** The admin adds the viewer on the settings page (one-time code in its
 * sheet), and the viewer's first sign-in in context a: new password,
 * authenticator app, recovery codes, in. This is the browser the account
 * remembers. Returns the viewer's account. */
async function addViewer(admin, base, ctxA, log) {
  const { page, account } = admin
  await openPeople(page, base)
  await page.click('button[data-add]')
  await page.getByLabel('Name').fill(VIEWER)
  await page.getByLabel('Your password').fill(account.password)
  await page.click('.open.new button.go')
  const sheet = page.locator('[role="dialog"] .onecode')
  await sheet.waitFor({ timeout: 10000 })
  const oneTime = hide(((await sheet.textContent()) ?? '').trim())
  await page.click('[role="dialog"] button.go:has-text("Done")')
  log(`the admin added ${VIEWER} (can only look) and was given a one-time code`)

  const viewer = await ctxA.newPage()
  await viewer.goto(`${base}/`)
  await enter(viewer, VIEWER, oneTime)
  await viewer.waitForSelector('h1:text-is("Set a new password")', { timeout: 10000 })
  const password = hide(randomBytes(24).toString('base64url'))
  await viewer.fill('input[placeholder="new password"]', password)
  await viewer.fill('input[placeholder="confirm password"]', password)
  await viewer.click('button:has-text("Set password")')
  await viewer.waitForSelector('h1:text-is("Add a second step")', { timeout: 10000 })
  await viewer.click('button.key:has-text("Authenticator app")')
  const secret = hide(((await viewer.locator('.secret').textContent({ timeout: 10000 })) ?? '').replace(/\s+/g, ''))
  if (!secret) throw new Error('holds: the second-step screen showed no secret for the viewer')
  const counter = step30()
  await viewer.fill('input[placeholder="6-digit code"]', hide(totpCode(secret, counter)))
  await viewer.click('button:has-text("Confirm")')
  await viewer.waitForSelector('.grid span', { timeout: 10000 })
  for (const c of await viewer.locator('.grid span').allTextContents()) hide(c.trim())
  await viewer.click('button:has-text("I have saved these")')
  await viewer.waitForSelector('.door', { state: 'detached', timeout: 10000 })
  log(`${VIEWER} signed in the first time from the first profile: a browser birdcage now remembers`)
  return { account: { username: VIEWER, password, secret, counter }, page: viewer }
}

/** Waits (up to ten seconds) until locator's text holds want. */
async function expectText(locator, want, what) {
  let got = ''
  for (let i = 0; i < 50; i++) {
    got = ((await locator.first().textContent({ timeout: 10000 }).catch(() => '')) ?? '').replace(/\s+/g, ' ').trim()
    if (got.includes(want)) return
    await sleep(200)
  }
  throw new Error(`holds: ${what}: expected to read ${JSON.stringify(want)}, got ${JSON.stringify(got)}`)
}

/** Journey 19. Leaves the viewer signed in on the second profile's page,
 * with its code step recorded. Returns that page and the viewer. */
async function heldThenAllowed({ base, admin, viewer, ctxB, log }) {
  const page = await ctxB.newPage()
  await page.goto(`${base}/`)
  await enter(page, viewer.username, viewer.password)
  viewer = await giveCode(page, viewer)
  await page.waitForSelector('h1:text-is("Your sign-in was held")', { timeout: 10000 })
  await expectText(page.locator('.f-held'), 'Everything you entered was right, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.', 'the held screen')
  await expectText(page.locator('.f-held'), 'Ask an admin to allow your next sign-in, then sign in again within ten minutes.', 'the held screen')
  if ((await page.locator('.who').count()) !== 0) throw new Error('holds: the held sign-in reached the dashboard')
  log(`${viewer.username} from a second profile: the door says "Your sign-in was held"`)

  await openPeople(admin.page, base)
  const r = row(admin.page, viewer.username)
  await expectText(r.locator('.tg.h'), 'sign-in held', 'the row pill')
  await expectText(r.locator('.hold'), 'A sign-in was held at', 'the row strip')
  await expectText(r.locator('.hold'), await browserNameOf(page), 'the row strip names the browser')
  await expectText(r.locator('.hold'), 'Everything entered was right, then it stopped here.', 'the row strip')
  await expectText(admin.page.locator('.ntc', { hasText: 'held' }), `A sign-in as ${viewer.username} was held at`, 'the band on the settings page')
  log('the admin sees the pill "sign-in held" and its strip on the row in settings, and the band')

  await useVerb(admin.page, viewer.username, 'allow next sign-in', admin.account.password, 'allow next sign-in')
  await expectText(r.locator('.done'), `Allowed. ${viewer.username}’s next sign-in goes through from any browser or place until`, 'the allow result line')
  if (!/allowed until/.test((await r.locator('.tg').allTextContents()).join(' '))) throw new Error('holds: no "allowed until" pill on the row after allowing')
  await r.locator('.hold').waitFor({ state: 'detached', timeout: 10000 })
  log('the admin allowed the next sign-in with their own password: strip gone, "allowed until" pill shown')

  // A normal sign-in, from the held screen itself.
  await enter(page, viewer.username, viewer.password)
  viewer = await giveCode(page, viewer)
  await page.waitForSelector('.door', { state: 'detached', timeout: 10000 })
  await expectText(page.locator('.status .who'), viewer.username, 'the name chip of the viewer')
  log(`${viewer.username} signed in from the second profile`)

  await openPeople(admin.page, base)
  if ((await r.locator('.tg.h').count()) !== 0 || (await r.locator('.hold').count()) !== 0) throw new Error('holds: the held pill or strip is still on the row after the allowed sign-in')
  if (/allowed until/.test((await r.locator('.tg').allTextContents()).join(' '))) throw new Error('holds: the allowance is still on the row after it was spent')
  if ((await admin.page.locator('.ntc', { hasText: 'held' }).count()) !== 0) throw new Error('holds: the held band is still shown after the allowed sign-in')
  log('after the viewer signed in: the pill, strip and band are gone, and the allowance is spent')
  return { page, viewer }
}

/** Journey 21. The viewer's page (signed in on the second profile) signs
 * out, five wrong passwords lock the account, the admin's main page shows
 * the band, `people` lands on the row, unlock, the viewer signs in at once. */
async function lockedThenUnlocked({ base, browser, admin, viewer, viewerPage, log }) {
  await viewerPage.click('.status button.who')
  await viewerPage.click('[role="menuitem"]:has-text("Sign out")')
  await viewerPage.waitForSelector('input[placeholder="account"]', { timeout: 10000 })

  // The admin's page is on the main page before the lock, so what shows
  // the band is the page's own 30-second poll, not a fresh load.
  await gotoReadingHolds(admin.page, `${base}/`, () => admin.page.locator('main[aria-label="the cage"]').waitFor({ timeout: 10000 }))
  if ((await admin.page.locator('.ntc', { hasText: 'locked out' }).count()) !== 0) throw new Error('holds: a locked-out band showed before anything was locked')

  // The guesses come from a browser the account has never seen: a browser
  // it remembers keeps an allowance of its own, so its own slips never lock
  // the owner out (gauntlet, #44).
  const stranger = await browser.newContext({ viewport: VIEWPORT })
  try {
    const guess = await stranger.newPage()
    await guess.goto(`${base}/`)
    // Five wrong passwords that reach the account. The address limit may
    // refuse one first (429, not counted against the account) while an
    // earlier unfinished attempt is still in its minute: that one is tried
    // again after a pause, the other wait these journeys cannot avoid.
    const deadline = Date.now() + 90000
    for (let counted = 0; counted < 5; ) {
      const wrong = hide(randomBytes(12).toString('base64url'))
      const typed = (selector, text) =>
        guess.fill(selector, text, { timeout: 10000 }).catch(() => {
          throw new Error(`holds: the sign-in screen's ${selector} field was not ready within 10 seconds (${counted} of 5 wrong passwords counted)`)
        })
      await typed('input[placeholder="account"]', viewer.username)
      await typed('input[placeholder="password"]', wrong)
      const [res] = await Promise.all([
        guess.waitForResponse((r) => r.url().endsWith('/api/auth/login') && r.request().method() === 'POST', { timeout: 10000 }),
        guess.click('button:has-text("Enter")'),
      ])
      if (res.status() === 401) counted++
      else if (res.status() !== 429) throw new Error(`holds: a wrong password for the viewer answered ${res.status()}, want 401`)
      else if (Date.now() > deadline) {
        // The reply is the same "too many attempts" for the address limit and
        // for an account that is already locked (gauntlet's reserveLogin),
        // so the two cannot be told apart from it.
        throw new Error(`holds: sign-in answered 429 for over 90 seconds with ${counted} of 5 wrong passwords counted: either the address limit (five unfinished attempts a minute) is still full, or ${viewer.username} was already locked before these guesses`)
      }
      else await sleep(2000)
    }
  } finally {
    await stranger.close()
  }
  log(`five wrong passwords for ${viewer.username} from a browser the account has not seen`)

  const band = admin.page.locator('.ntc', { hasText: 'locked out' })
  await band.waitFor({ timeout: 35000 })
  await expectText(band, `${viewer.username} is locked out until`, 'the amber band on the main page')
  await expectText(band, 'Too many failed sign-ins. It lifts itself then.', 'the amber band on the main page')
  if ((await band.locator('button', { hasText: 'hide' }).count()) !== 0) throw new Error('holds: a locked-out band offers hide')
  log('within 30 seconds the admin, on the main page, sees the amber band "is locked out until"')

  await band.locator('a.lk', { hasText: 'people' }).click()
  await admin.page.waitForFunction(() => document.activeElement?.dataset?.verb === 'unlock', undefined, { timeout: 10000 })
  const focusedRow = await admin.page.evaluate(() => document.activeElement.closest('li[data-row]')?.textContent ?? '')
  if (!focusedRow.includes(viewer.username)) throw new Error('holds: `people` did not land on the viewer’s row')
  await expectText(row(admin.page, viewer.username).locator('.tg.h'), 'locked out', 'the row pill')
  log('`people` lands on the viewer’s row with the unlock button focused')

  await useVerb(admin.page, viewer.username, 'unlock', admin.account.password, 'unlock')
  await expectText(row(admin.page, viewer.username).locator('.done'), `Unlocked. ${viewer.username} can sign in now`, 'the unlock result line')
  await admin.page.locator('.ntc', { hasText: 'locked out' }).waitFor({ state: 'detached', timeout: 10000 })
  log('unlocked with the admin’s password: the band is gone')

  await enter(viewerPage, viewer.username, viewer.password)
  viewer = await giveCode(viewerPage, viewer)
  await viewerPage.waitForSelector('.door', { state: 'detached', timeout: 10000 })
  log(`${viewer.username} signed in at once after the unlock`)
  return viewer
}

/** Journey 20. A fresh profile: the lone admin is held, the escape code
 * comes from the log and is typed on the escape screen. */
async function escaped({ base, browser, admin, birdcageLog, log }) {
  const ctx = await browser.newContext({ viewport: VIEWPORT })
  try {
    const page = await ctx.newPage()
    await page.goto(`${base}/`)
    const before = birdcageLog().length
    await enter(page, admin.account.username, admin.account.password)
    const account = await giveCode(page, admin.account)
    await page.waitForSelector('h1:text-is("Your sign-in was held")', { timeout: 10000 })
    log(`${account.username} (the only admin) from a fresh profile: held`)

    let code = null
    for (let i = 0; i < 50 && !code; i++) {
      code = escapeCodeFrom(birdcageLog().slice(before))
      if (!code) await sleep(200)
    }
    if (!code) throw new Error('holds: birdcage never logged an escape code for the held lone admin')
    hide(code)
    log('birdcage logged an escape code for the held sign-in')

    await page.click('button:has-text("Have an escape code from birdcage’s log?")')
    await page.waitForSelector('h1:text-is("Enter the escape code")', { timeout: 10000 })
    await page.fill('input[placeholder="escape code"]', code)
    await page.click('button:has-text("Sign in with the code")')
    await page.waitForSelector('.door', { state: 'detached', timeout: 10000 })
    await expectText(page.locator('.status .who'), `${account.username} (admin)`, 'the name chip after the escape code')
    log(`the escape code was typed on the escape screen: signed in as ${account.username}`)
    return account
  } finally {
    await ctx.close()
  }
}

/**
 * Runs the three journeys against birdcage at base, from the admin's page
 * (signed in as account, in the browser the account remembers). browser is
 * the Playwright browser; birdcageLog() returns birdcage's log so far;
 * log(message) reports each step. Leaves the admin signed in on the main
 * page with the viewer removed, and returns the admin's account with the
 * time step of its last code.
 */
export async function holdsJourneys({ base, browser, page, account, birdcageLog, log: say = () => {} }) {
  const started = Date.now()
  const log = (message) => say(`[+${Math.round((Date.now() - started) / 1000)} s] ${message}`)
  const admin = { page, account }
  const ctxA = await browser.newContext({ viewport: VIEWPORT })
  const ctxB = await browser.newContext({ viewport: VIEWPORT })
  try {
    const first = await addViewer(admin, base, ctxA, log)
    let viewer = first.account

    const held = await heldThenAllowed({ base, admin, viewer, ctxB, log })
    viewer = held.viewer

    const after = await escaped({ base, browser, admin, birdcageLog, log })
    await lockedThenUnlocked({ base, browser, admin, viewer, viewerPage: held.page, log })

    // The later steps expect the one admin and the main page.
    await openPeople(page, base)
    await useVerb(page, VIEWER, 'remove', account.password, `remove ${VIEWER}`)
    await row(page, VIEWER).waitFor({ state: 'detached', timeout: 10000 })
    await page.goto(`${base}/`)
    await page.locator('main[aria-label="the cage"]').waitFor({ timeout: 10000 })
    log(`${VIEWER} removed; the admin is on the main page; the journeys took ${Math.round((Date.now() - started) / 1000)} s`)
    return after
  } catch (err) {
    // Said here as well: the smoke's own clean-up can end the run before it reports.
    console.error(redactSecrets(`holds: FAILED -- ${err?.message ?? err}`))
    throw err
  } finally {
    await ctxA.close()
    await ctxB.close()
  }
}
