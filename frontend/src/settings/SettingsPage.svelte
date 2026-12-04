<script lang="ts">
  // #276 slice 3 (ADR-0021, round 28): the admin-only settings page. Each section is named in the left
  // margin and sets its rows in one 812 px column. People and keys so far; the keep-for section is a
  // later slice.
  import People from './People.svelte'
  import Keys from './Keys.svelte'

  let { me, hasTOTP, passkeys }: { me: string; hasTOTP: boolean; passkeys: number } = $props()
</script>

<div class="grp">admins only</div>
<div class="hero">Settings</div>
<div class="set">
  <section class="sec" aria-label="people">
    <div class="sec-h"><span class="lbl">people</span></div>
    <div class="sec-b"><People {me} {hasTOTP} {passkeys} /></div>
  </section>
  <section class="sec" aria-label="keys">
    <div class="sec-h"><span class="lbl">keys</span></div>
    <div class="sec-b"><Keys /></div>
  </section>
</div>

<style>
  .grp {
    padding-top: 10px;
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-3);
    text-transform: uppercase;
  }
  .hero {
    margin-top: 10px;
    font: 500 26px/1.2 var(--sans);
    color: var(--ink);
    letter-spacing: -0.01em;
  }
  .set {
    max-width: 1000px;
    margin-top: 24px;
  }
  .sec {
    display: grid;
    grid-template-columns: 188px minmax(0, 1fr);
    padding-bottom: 30px;
  }
  .sec-h {
    display: flex;
    align-items: baseline;
    gap: 16px;
    border-top: 1px solid var(--hair-2);
    padding: 17px 0 0;
  }
  .sec-b {
    border-top: 1px solid var(--hair-2);
  }
  .lbl {
    font: 600 9.5px var(--mono);
    letter-spacing: 0.16em;
    color: var(--ink-2);
    text-transform: uppercase;
  }
</style>
