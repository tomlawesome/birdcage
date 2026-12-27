<script lang="ts">
  // #60 slice 3 (round 32, "a fourth section and a band"): the settings page's phone alerts. One row for each
  // channel in the kit's row shape, then a last row saying what sends an alert, with the test verb at its right
  // and the answer under the sentence. The status is the cage's own read, held by App (the notice under the top
  // bar draws from the same answer); after a test the section asks App to read it again, so the row and the
  // notice follow at once.
  import { onDestroy, tick } from 'svelte'
  import { ApiError, notifySignedOut, sendPhoneAlertsTest } from '../lib/api'
  import { writeErrorText } from '../lib/adminWrite'
  import { CHANNEL_LABEL, factsOf, failingLine, isFailing, pillOf, testAnswers, type PhoneChannelName } from '../lib/phoneAlerts'
  import type { PhoneAlertsStatus } from '../lib/types'
  import { PHONE_ALERTS_NOT_LOADED } from '../account/messages'
  import { gone, sentence } from './refusal'
  import './kit.css'

  let {
    status,
    tried,
    now,
    reread,
  }: { status: PhoneAlertsStatus | null; tried: boolean; now: string; reread: () => Promise<void> } = $props()

  const NAMES: PhoneChannelName[] = ['ntfy', 'apprise']
  const SET_UP = {
    ntfy: ['BIRDCAGE_ALERTS_NTFY_URL', 'BIRDCAGE_ALERTS_NTFY_TOPIC', 'BIRDCAGE_ALERTS_NTFY_TOKEN_FILE'],
    apprise: ['BIRDCAGE_ALERTS_APPRISE_URL', 'BIRDCAGE_ALERTS_APPRISE_KEY'],
  }
  const SENT_BY = 'An alert is sent when a deploy token is used a second time.'
  const TOO_SOON = 'Wait a few seconds, then try again.'

  type Answer = { text: string; alert: boolean; host?: boolean }
  let busy = $state(false)
  let answers = $state<Answer[]>([])
  let alive = true
  let rootEl: HTMLElement | undefined = $state()
  onDestroy(() => (alive = false))

  let anyOn = $derived(status !== null && (status.ntfy.configured || status.apprise.configured))

  /** One request at a time; every outcome re-reads the status, because a test counts as a send. */
  async function test() {
    if (busy) return
    busy = true
    answers = []
    try {
      const r = await sendPhoneAlertsTest()
      if (alive) answers = testAnswers(r)
    } catch (err) {
      if (!alive) {
        await reread()
        return
      }
      if (gone(err)) notifySignedOut()
      else if (err instanceof ApiError && err.status === 429 && err.kind === 'test-alert-too-soon') answers = [{ text: TOO_SOON, alert: true }]
      else if (err instanceof ApiError && err.status === 403 && err.kind === 'admin-writes-off') answers = [{ text: writeErrorText('selftest', err), alert: true, host: true }]
      else answers = [{ text: sentence(err), alert: true }]
    } finally {
      busy = false
    }
    await reread()
    if (!alive) return
    // The verb was replaced while sending, which drops focus: it comes back to the verb.
    await tick()
    const ae = document.activeElement
    if (alive && (ae === null || ae === document.body)) rootEl?.querySelector<HTMLElement>('button.lk')?.focus({ preventScroll: true })
  }
</script>

<div class="phone setkit" bind:this={rootEl}>
  {#if status === null}
    {#if tried}<p class="refuse" role="alert">{PHONE_ALERTS_NOT_LOADED}</p>{/if}
  {:else}
    <ul>
      {#each NAMES as name (name)}
        {@const c = status[name]}
        {@const pill = pillOf(c)}
        <li>
          <div class="pr">
            <span>
              <span class="id"><span class="nm">{CHANNEL_LABEL[name]}</span><span class="tg" class:a={pill === 'on'} class:f={pill === 'failing'}>{pill}</span></span>
              {#if !c.configured}
                <span class="hint">Set it up with {#each SET_UP[name] as v, i (v)}{#if i > 0}{i === SET_UP[name].length - 1 ? ' and ' : ', '}{/if}<code>{v}</code>{/each} on the host.</span>
              {:else}
                {#if isFailing(c)}<span class="why">{failingLine(name, c, now)}</span>{/if}
                <span class="fx">{factsOf(name, c, now)}</span>
              {/if}
            </span>
            <span class="vb"></span>
          </div>
        </li>
      {/each}
    </ul>
    <div class="pr tst">
      <span>
        <span class="hint">{SENT_BY}</span>
        {#each answers as a (a.text)}
          {#if a.alert}
            <p class="res refuse" role="alert">{a.text}{#if a.host}{' '}<code>birdcage alerts test</code> on the host still works.{/if}</p>
          {:else}
            <p class="res">{a.text}</p>
          {/if}
        {/each}
      </span>
      <span class="vb">
        {#if busy}
          <span class="said" aria-busy="true">sending…</span>
        {:else if anyOn}
          <button type="button" class="lk" onclick={test}>send a test alert</button>
        {:else}
          <span class="said">Nothing to test: no channel is set up.</span>
        {/if}
      </span>
    </div>
  {/if}
</div>

<style>
  /* Round 32's twelve lines, on the app's tokens: amber is --now. */
  .phone .tg.f {
    color: var(--now);
    border-color: color-mix(in srgb, var(--now) 45%, transparent);
  }
  .phone .why {
    display: block;
    margin-top: 7px;
    font: 13px/1.5 var(--sans);
    color: var(--ink);
  }
  .phone .hint {
    display: block;
    margin-top: 4px;
    font: 12px/1.5 var(--sans);
    color: var(--ink-2);
  }
  .phone .hint code,
  .phone .res code {
    font: 11.5px var(--mono);
  }
  .phone .why + .fx {
    margin-top: 5px;
  }
  .phone .fx {
    line-height: 1.5;
  }
  .phone .res {
    margin: 8px 0 0;
    font: 13px/1.5 var(--sans);
    color: var(--ink-2);
  }
  .phone .res + .res {
    margin-top: 2px;
  }
  .phone .res.refuse {
    color: var(--ink);
  }
  /* The last row: what sends an alert at the left, the test verb at the right, its answer under the sentence. */
  .phone .tst {
    align-items: start;
    border-bottom: 0;
  }
  .phone .tst .hint {
    margin-top: 0;
  }
</style>
