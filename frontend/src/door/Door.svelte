<script lang="ts">
  // The sign-in door (issue #8, ADR-0017): mikroview's door between cage
  // bars. Shows the screen doorFor(session) names and moves between the
  // screens as docs/design/sign-in-screens.md describes. After every step
  // that could finish signing in it reads the session again, and calls
  // onenter once the server says the account is signed in with nothing
  // owed.
  //
  // The password typed during this visit is held here, in memory only,
  // so a second step owed straight after signing in does not ask for it
  // again. It is dropped as soon as it cannot be needed: on the way back
  // to sign in, when the sign-in is held, and on entering.
  //
  // Each screen awaits the promise proceed() returns, so it stays busy
  // (and a second submit sends nothing) until the session has been read
  // again; and proceed() itself runs one read at a time and enters once.
  //
  // How it moves (issue #261, ADR-0017 decision 10) is round 22's
  // door.js: the bars rise on arriving, beads climb the posts while a
  // form waits for the server, a refusal shocks the cage, one screen
  // hands over to the next, and the door opens (`leaving`) or closes
  // (`arrival` 'close') over the dashboard. Still (reduced motion, or a
  // frozen frame) every change is a cut and the cage is left alone.
  import { flushSync, tick, untrack } from 'svelte'
  import { doorFor, readSession, type SessionState } from '../lib/auth'
  import Bars from './Bars.svelte'
  import type { Cage } from './bars'
  import CodeStep from './CodeStep.svelte'
  import Escape from './Escape.svelte'
  import Expired from './Expired.svelte'
  import FirstRun from './FirstRun.svelte'
  import NewPassword from './NewPassword.svelte'
  import SecondStep from './SecondStep.svelte'
  import SignIn from './SignIn.svelte'
  import { FAILED, TIMED_OUT, type Message } from './messages'
  import { isRefusal, provideMotion } from './motion'
  import './door.css'

  let {
    session,
    onenter,
    leaving = false,
    arrival = 'cold',
    frozenAt,
  }: {
    session: SessionState
    /** Signed in with nothing owed; given the session that says so.
     * Called at most once. */
    onenter: (session: SessionState) => void
    /** The door is opening onto the dashboard: the halves part. */
    leaving?: boolean
    /** 'close': the door comes back over the dashboard (signing out, a
     * session expiring); 'cold': it is the first thing drawn. */
    arrival?: 'cold' | 'close'
    /** Draw the bars still, this many seconds in (the pixel gate). */
    frozenAt?: number
  } = $props()

  type Screen = 'signin' | 'held' | 'escape' | 'code' | 'firstrun' | 'choose' | 'newpassword' | 'expired' | 'in'
  let current: SessionState = $state(untrack(() => session))
  // What the SSO callback put in the address; read only when the door
  // opens on sign in.
  const back = untrack(() => (doorFor(session) === 'signin' ? ssoReturn() : null))
  let screen: Screen = $state(untrack(() => back?.screen ?? doorFor(session)))
  // The sign-in now held, or owing a passkey, came by SSO.
  let bySso = $state(back?.screen === 'held' || back?.screen === 'code')
  let typed = $state('')
  let methods: string[] = $state([])
  let notice: Message | null = $state(back?.notice ?? null)
  // Each new arrival at a screen remounts it, so it starts clean.
  let visit = $state(0)

  const still = untrack(() => frozenAt != null) || (typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches)
  let cage: Cage | null = null
  let doorEl: HTMLElement | undefined = $state()
  let stackEl: HTMLElement | undefined = $state()
  // The form is shown (the column risen); the dashboard shows unsaturated
  // through the expired dark; the form's light dips after a refusal.
  let atDoor = $state(still)
  let lit = $state(untrack(() => arrival === 'close'))
  let zapping = $state(false)
  let zapTimer: ReturnType<typeof setTimeout> | undefined
  let asked = false
  const timers: ReturnType<typeof setTimeout>[] = []
  $effect(() => () => {
    for (const t of timers) clearTimeout(t)
    clearTimeout(zapTimer)
    swapping?.finish()
  })

  const dimOf = (s: Screen) => (s === 'expired' ? 0.8 : 1)

  /** The cage has started: arrive (door.js, "Arriving cold", and close()). */
  function started(c: Cage) {
    cage = c
    const dim = dimOf(screen)
    if (still) return c.set({ open: 0, side: dim, mid: dim })
    if (arrival === 'close') {
      c.set({ side: dim, mid: 0, open: 1, glow: 0 })
      void c.to({ mid: dim }, 300, 'out', 260)
      const shut = c.to({ open: 0 }, 560, 'out')
      timers.push(setTimeout(() => (atDoor = true), 380))
      void shut.then(() => c.to({ glow: 0.8 }, 90)).then(() => c.to({ glow: 0 }, 380))
      // Expired: the dashboard behind goes from lit to half-saturated.
      void doorEl?.getBoundingClientRect()
      lit = false
      return
    }
    if (screen === 'expired') {
      c.set({ side: 0.8, mid: 0.8, grow: 1 })
      atDoor = true
      return
    }
    // The door from nothing: the posts rise first, the bars follow
    // outward, the form fades in while they do.
    c.set({ grow: 0 })
    void c.to({ grow: 1 }, c.growTime(), 'lin')
    timers.push(setTimeout(() => (atDoor = true), 140))
  }

  // Entering (door.js enter()): the posts brighten, the form goes, the
  // dashboard shows between the posts, then the halves part. The app
  // removes the door on its own timer.
  $effect(() => {
    if (!leaving || still) return
    untrack(() => {
      const c = cage
      if (!c) return
      asked = false
      c.rest()
      void c.to({ glow: 1 }, 120)
      void c.to({ mid: 0 }, 240, 'out', 130)
      void c.to({ open: 1 }, 700, 'inout', 110)
    })
  })

  /** The answer came and it was not a refusal: no more beads. */
  function quiet() {
    if (!asked) return
    asked = false
    cage?.rest()
  }

  function zap() {
    clearTimeout(zapTimer)
    if (zapping) {
      zapping = false
      flushSync()
      void doorEl?.getBoundingClientRect()
    }
    zapping = true
    zapTimer = setTimeout(() => (zapping = false), 800)
  }

  function flash(el: HTMLElement | null | undefined) {
    if (!el) return
    el.classList.remove('flash')
    void el.getBoundingClientRect()
    el.classList.add('flash')
    el.addEventListener('animationend', () => el.classList.remove('flash'), { once: true })
  }

  // ---- one screen to the next (door.js swap() and glide()) -------------
  // The new screen is in the page at once; a copy of the old form, which
  // nothing can reach, fades where it was. The stack is held so the
  // wordmark does not jump, then glides to its new place as the new form
  // rises in. Without a fade to show (still, or no transition styled),
  // the change is a cut.
  let swapping: { finish: () => void } | null = null
  const forms = () => stackEl?.querySelector<HTMLFormElement>('form:not(.outgoing)') ?? null
  const fades = (el: Element) => parseFloat(getComputedStyle(el).transitionDuration) > 0
  const wmTop = () => stackEl?.querySelector('.wm-box')?.getBoundingClientRect().top ?? 0
  /** The stack's own vertical offset now, mid-glide included. */
  function shift(): number {
    if (!stackEl) return 0
    try {
      return new DOMMatrixReadOnly(getComputedStyle(stackEl).transform).m42
    } catch {
      return 0
    }
  }
  /** Puts the stack d pixels from where its layout puts it, with no
   * transition, ready to glide home. */
  function hold(d: number) {
    if (!stackEl) return
    stackEl.style.transition = 'none'
    stackEl.style.transform = `translateY(${d}px)`
    void stackEl.getBoundingClientRect()
  }
  function release() {
    if (!stackEl) return
    stackEl.style.transition = ''
    stackEl.style.transform = ''
  }

  function copyOf(form: HTMLFormElement, box: { left: number; top: number; width: number }): HTMLElement {
    const ghost = form.cloneNode(true) as HTMLFormElement
    const from = form.querySelectorAll('input, canvas')
    ghost.querySelectorAll('input, canvas').forEach((el, i) => {
      const src = from[i]
      // A password is never copied (cloning copies what was typed): the
      // same number of dots looks the same.
      if (el instanceof HTMLInputElement && src instanceof HTMLInputElement) el.value = src.type === 'password' ? '•'.repeat(src.value.length) : src.value
      else if (el instanceof HTMLCanvasElement && src instanceof HTMLCanvasElement)
        try {
          el.getContext('2d')?.drawImage(src, 0, 0)
        } catch {
          // A blank square for the moment it fades is fine.
        }
    })
    ghost.querySelectorAll('[id]').forEach((el) => el.removeAttribute('id'))
    ghost.classList.remove('pre', 'out')
    ghost.classList.add('outgoing')
    ghost.setAttribute('aria-hidden', 'true')
    ghost.inert = true
    Object.assign(ghost.style, { position: 'absolute', left: `${box.left}px`, top: `${box.top}px`, width: `${box.width}px`, margin: '0' })
    return ghost
  }

  async function swap(change: () => void | Promise<void>) {
    quiet()
    swapping?.finish()
    const old = forms()
    if (still || !stackEl || !old || !fades(old)) {
      await change()
      return
    }
    const sr = stackEl.getBoundingClientRect(),
      fr = old.getBoundingClientRect()
    const ghost = copyOf(old, { left: fr.left - sr.left, top: fr.top - sr.top, width: fr.width })
    const y0 = wmTop()
    await change()
    await tick()
    const next = forms()
    if (!stackEl || next === old) return // the same form: the stack glides by itself (below)
    stackEl.append(ghost)
    stackEl.style.transition = 'none'
    stackEl.style.transform = 'none'
    hold(y0 - wmTop())
    next?.classList.add('pre')
    void ghost.getBoundingClientRect()
    ghost.classList.add('out')
    const done = () => {
      clearTimeout(t)
      ghost.remove()
      swapping = null
      release()
      void next?.getBoundingClientRect()
      next?.classList.remove('pre')
    }
    const t = setTimeout(done, 110)
    swapping = { finish: done }
  }

  // A form that changes height in place (a message arrives or goes, the
  // code step changes mode) moves the centred wordmark: carry it across.
  $effect(() => {
    const stack = stackEl
    if (still || !stack || typeof ResizeObserver !== 'function') return
    const layout = () => wmTop() - shift()
    let rest = layout()
    let size = `${innerWidth}x${innerHeight}`
    const ro = new ResizeObserver(() => {
      const now = layout(),
        was = rest,
        sized = `${innerWidth}x${innerHeight}`
      rest = now
      if (sized !== size || swapping || Math.abs(was - now) < 0.5) return void (size = sized)
      hold(shift() + was - now)
      release()
    })
    ro.observe(stack)
    return () => ro.disconnect()
  })

  provideMotion({
    ask(from) {
      if (still || !cage || !from) return
      const r = from.getBoundingClientRect()
      asked = true
      cage.ask(r.top + r.height / 2)
    },
    answered(err, emptied) {
      if (still) return
      if (err !== undefined && isRefusal(err)) {
        asked = false
        cage?.shock()
        zap()
        void tick().then(() => flash(emptied))
      } else quiet()
    },
    swap,
  })

  /** ?ssoError=<code> or ?prove=1 from the SSO callback: which screen
   * and message it means, once; both are then removed from the address
   * (other parameters and the hash stay). */
  function ssoReturn(): { screen: Screen; notice?: Message } | null {
    if (typeof location === 'undefined') return null
    const q = new URLSearchParams(location.search)
    const code = q.get('ssoError')
    const prove = q.get('prove')
    if (code === null && prove === null) return null
    q.delete('ssoError')
    q.delete('prove')
    const rest = q.toString()
    history.replaceState(history.state, '', location.pathname + (rest ? '?' + rest : '') + location.hash)
    if (code === null) return { screen: prove === '1' ? 'code' : 'signin' }
    if (code === 'refused') return { screen: 'held' }
    return {
      screen: 'signin',
      notice: {
        text:
          code === 'not_permitted'
            ? 'Your account signed in but is not permitted to use this birdcage.'
            : 'SSO sign-in failed. Try again, or sign in with your password.',
      },
    }
  }

  function go(next: Screen, why: Message | null = null) {
    const from = screen
    if (dimOf(from) !== dimOf(next) && cage) {
      if (still) cage.set({ side: dimOf(next), mid: dimOf(next) })
      else void cage.to({ side: dimOf(next), mid: dimOf(next) }, 300)
    }
    void swap(() => {
      if (next === 'signin' || next === 'held' || next === 'escape') typed = ''
      notice = why
      screen = next
      visit++
    })
  }

  let reading: Promise<void> | null = null
  let entered = false

  /** Re-read the session and continue by it. A call while a read is in
   * flight shares it; after entering, nothing more happens. Entering
   * with motion keeps the form as it is, still busy, while the door
   * opens: the promise never settles. */
  function proceed(): Promise<void> {
    if (entered) return Promise.resolve()
    reading ??= (async () => {
      let s: SessionState
      try {
        s = await readSession()
      } catch {
        return go('signin', { text: FAILED })
      }
      current = s
      const next = doorFor(s)
      if (next === 'in') {
        entered = true
        typed = ''
        if (still) screen = 'in'
        onenter(s)
        if (!still) await new Promise<never>(() => {})
      } else go(next)
    })().finally(() => (reading = null))
    return reading
  }

  const keep = (pw: string) => (typed = pw)
</script>

<div class="door" data-state={screen} class:at-door={atDoor && !leaving} class:leaving class:lit={lit || leaving} class:zap={zapping} bind:this={doorEl}>
  <div class="screen">
    <Bars {frozenAt} oncage={started} />
    <div class="stack" bind:this={stackEl}>
      <div class="wm-box"><span class="wm">BIRD<em>CAGE</em></span></div>
      {#key visit}
        {#if screen === 'signin' || screen === 'held'}
          <SignIn
            ssoAvailable={current.ssoAvailable}
            {notice}
            hold={screen === 'held' ? (bySso ? 'sso' : 'password') : null}
            onaccount={(pw) => (keep(pw), proceed())}
            onsecondfactor={(list, pw) => ((methods = list), (bySso = false), keep(pw), go('code'))}
            onheld={() => ((bySso = false), go('held'))}
            onescape={() => go('escape')}
          />
        {:else if screen === 'code'}
          <CodeStep
            {methods}
            ssoProve={bySso}
            onaccount={proceed}
            ontimedout={() => go('signin', { text: TIMED_OUT })}
            onheld={() => go('held')}
            onescape={() => go('escape')}
          />
        {:else if screen === 'escape'}
          <Escape
            sso={bySso}
            ssoAvailable={current.ssoAvailable}
            onaccount={proceed}
            ontimedout={() => go('signin', { text: TIMED_OUT })}
            onsignin={() => go('signin')}
          />
        {:else if screen === 'firstrun'}
          <FirstRun oncreated={(pw) => (keep(pw), proceed())} onconflict={proceed} />
        {:else if screen === 'choose'}
          <SecondStep session={current} password={typed} onpassword={keep} ondone={proceed} onsignin={() => go('signin')} />
        {:else if screen === 'newpassword'}
          <NewPassword onchanged={(pw) => (keep(pw), proceed())} onsignin={() => go('signin')} />
        {:else if screen === 'expired'}
          <Expired session={current} onresumed={proceed} onsignin={() => go('signin')} />
        {/if}
      {/key}
    </div>
  </div>
</div>
