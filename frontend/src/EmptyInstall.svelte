<script lang="ts">
  // #168 S3: what the page shows below the band when nothing is enrolled.
  // Copy and look are from docs/design/concepts/round-19/
  // direction-ap-reflow-pruned.html, scene ap-empty. The commands are the
  // ones the Go side accepts: `birdcage settings set`, the
  // BIRDCAGE_ADVERTISE_HOST environment variable, `birdcage agent enrol`.
</script>

<p class="lede">
  The cage is empty, not quiet: nothing is being watched. Three commands on the machine running birdcage put the
  first canary on the trace.
</p>
<ol class="steps" aria-label="First three steps">
  <li>
    <span class="k">once</span>
    <span>
      <b>Give the cage its two addresses — where an admin approval and a release each go.</b><br />
      <code>birdcage settings set admin_approval_address "ops@example.net"</code>
      <span class="why">and the same for <code>release_address</code>. Enrolment refuses to mint a token until both are set.</span>
    </span>
  </li>
  <li>
    <span class="k">once</span>
    <span>
      <b>Tell the canaries where this cage is.</b><br />
      <code>BIRDCAGE_ADVERTISE_HOST=birdcage.example.net</code>
      <span class="why">in birdcage's own environment, before it starts.</span>
    </span>
  </li>
  <li>
    <span class="k">each</span>
    <span>
      <b>Name the canary and the lane it watches.</b><br />
      <code>birdcage agent enrol --name canary-lan --lane lan</code>
      <span class="why">prints one <code>docker run</code> to paste on the canary host, and how long its token lasts. The trace starts with its first heartbeat.</span>
    </span>
  </li>
</ol>

<style>
  /* Below 1600x1000 the intro and the steps flow (ADR-0018); the canvas
     query at the end puts them at the coordinates they were drawn at. */
  .lede {
    max-width: 900px;
    margin: 150px 0 0;
    font: 13px/1.55 var(--sans);
    color: var(--ink-2);
  }
  .steps {
    max-width: 980px;
    margin: 28px 0 0;
    padding: 0;
    list-style: none;
    display: grid;
    row-gap: 14px;
    font: 13px/1.5 var(--sans);
    color: var(--ink-2);
  }
  .steps li {
    display: grid;
    grid-template-columns: 26px 1fr;
    column-gap: 12px;
  }
  .k {
    font: 600 11px var(--mono);
    color: var(--ink-3);
    letter-spacing: 0.1em;
    padding-top: 3px;
  }
  b {
    color: var(--ink);
    font-weight: 600;
  }
  code {
    display: inline-block;
    margin-top: 3px;
    padding: 3px 9px;
    border: 1px solid var(--hair-2);
    border-radius: 5px;
    background: var(--raised);
    font: 12px var(--mono);
    color: var(--ink);
  }
  .why {
    display: block;
    font-size: 12px;
    color: var(--ink-3);
    margin-top: 2px;
  }
  .why code {
    display: inline;
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    font-size: 11.5px;
  }

  @media (min-width: 1600px) and (min-height: 1000px) {
    .lede {
      position: absolute;
      left: 54px;
      top: 134px;
      width: 900px;
      max-width: none;
      margin: 0;
    }
    .steps {
      position: absolute;
      left: 54px;
      top: 420px;
      width: 980px;
      max-width: none;
      margin: 0;
    }
  }
</style>
