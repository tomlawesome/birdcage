# Design round 19 — the unfinished dashboard (#168)

Date: 2026-11-24. Picked by the owner as the next design dialogue
(83a). The steer: "confirming operation, improving and making the core
function of reporting work is really key".

Numbered 19, not 8: rounds 8–18 are the sign-in door (ADR-0017), so the
next free folder and the next free letters (AO, AP after round 18's AN)
are used. Letters never restart.

## The problem

#168 lists what makes the built dashboard feel unfinished: a canvas
fixed at 1600 × 1000 with overflow hidden, so a smaller window clips the
right-hand panel and the events under the footer; an empty install
that says nothing about what to do next; a rail and tabs that offer
Visitors, Audit log and Settings pages that do not exist; pills that do
nothing; a deck that says THE TRACE where the tab says the cage; a
visitors glyph that reads as ©.

Five calls. Two are contested and get a direction each way; three have
one proposal both directions share.

## The ratified base, carried forward

The shell is ADR-0004 (round 6 M), unchanged, verbatim:

1. **The band.** Four heartbeat lines, one per canary, 12 px apart, the
   full width of the page, under a sentence that says what matters now.
   One time axis: the last quarter hour stretched, the day compressed,
   the fortnight squeezed; the right edge is "now". A line is a canary's
   heartbeat: unbroken means it is phoning home.
2. **A rise is a visitor.** Each hit is a smooth bump above its canary's
   line, coloured by kind (sweep, repeat, from inside, one touch), with
   its words at the top: what was tried, then `who → canary · when`. A
   visitor with many hits gets one labelled rise and low unlabelled
   ripples. Labels never cross a bump or another label; in the last
   300 px they hang left.
3. **A drop is silence.** A silent canary's line curves below the band
   and runs on as dashed grey, with a hollow marker at the last heartbeat
   and a sentence. Silence is a fault, not a visitor: ink, never alarm
   colour.
4. **Tiles beneath the band**, one per canary: name, status sentence,
   listening ports, hits in range, actions when there are any. The tile
   is a box whose 1 px outline is the canary's colour. A silent canary's
   box becomes a dashed grey outline with no fill — the same mark as its
   dropped line.
5. **Events beneath the tiles**: one row per visitor (time, kind,
   sentence, pill actions), newest first; on a quiet day one line of
   prose.
6. **Identity** follows mikroview: free chrome on the void, wordmark,
   range chips top right, sideways deck on the right edge, sentences as
   interface, colour as meaning (lane colours identify canaries, kind
   colours identify visitors, green means ok, amber only ever means
   "now"), mono for data and sans for prose.

And the canary page, round 7 O ("22 O", 2026-09-23), verbatim:

1. **The line, alone**: this canary's band line at its own scale (rises
   up to 60 px), with the fortnight's earlier silences marked on it as
   the same hollow ink circle the band uses.
2. **Self-test marks**, both ink, no new colour: a hollow tick *under*
   the line is birdcage testing its own canary (04:00 daily), placed
   under the line so it is never read as a visitor; a filled tick with
   words *above* the line is a run that failed.
3. **Self-test as a ledger**: one outlined card per service, outlined
   in the grade's colour (`--ok` answered, `--ink` did not answer,
   dashed `--ink-3` untested); the grade word (marked, challenge-marked,
   attributed) under the answer. Untested is not a fault.
4. **History as a thread**: every state the canary has been in, newest
   first, one line each, with the band's own dots down the left.
5. **Facts** in a column to the right; actions as pills under them, only
   the ones the state earns (run the self-test now, lookback in
   mikroview, mark as maintenance).

No new colour this round. The state-history strip (one bar per canary
under the tiles, as built) is kept in both directions.

## Directions

| Letter | Name | Twist |
|-------:|------|-------|
| AO | **Scale to fit · the full cage** | The 1600 × 1000 poster is kept and scaled as one piece to the window, so nothing clips and nothing scrolls. The rail and tabs stay and every word on them is a page: Visitors, Audit log and Settings are built. Four tabs, four deck words, the same words. |
| AP | **Reflow · the cage pruned** | The page becomes a fluid column: the band is redrawn at the window's width with its words at full size, the tiles wrap to two columns, the sections follow in flow and the window scrolls. The tab row goes; the deck lists the cage and its canaries, one lane-coloured entry each. Visitors, Audit log and Settings leave the chrome until their APIs exist; the about sheet says where each lives today. |

Plain scroll at 1600 wide was tried and dropped before the round: at
1280 it gives a horizontal scrollbar and the band's right edge, which is
"now", goes off screen.

## Shared by both directions (the uncontested calls)

- **The empty install.** The axis and the brink are drawn with no
  lines; one italic line says the trace runs here once a canary phones
  home. Three numbered steps on the page, each with its command:
  set the two addresses with `birdcage settings set`, set the advertise
  host, enrol with `birdcage agent enrol`. Tiles and state history are
  not shown when there is nothing to show. Status strip reads
  `NOTHING ENROLLED`; the footer says "the cage is empty, not quiet".
  "An empty history is the cage working" is never shown on an empty
  install.
- **Pills.** "run the self-test now" and "mark as maintenance" are real
  (#227) and stay. "raw lines" becomes an in-place expander under its
  row: the agent's own lines, time · service · what · from. "lookback in
  mikroview" stays behind `MIKROVIEW_LINKS_LIVE` until the link works.
  "which device?" and "clear with a note" are not drawn until they are
  wired. The (i) button opens an about sheet: version, image digest,
  how to read the page.
- **Naming.** "the cage", everywhere; the deck never says THE TRACE.
  The ◎ glyph is dropped from the status strip; the count reads
  `0 visitors` on its own.

## Scenes

AO (`direction-ao-scale-full-cage.html`), seven:

1. the empty install — `ao-empty`
2. the sweep night in a 1280 × 800 window — `ao-night-1280`
3. canary-iot, deaf on telnet, 1280 × 800 — `ao-iot-1280`
4. visitors — `ao-visitors`
5. audit log — `ao-audit`
6. settings — `ao-settings`
7. the (i) button — `ao-about`

AP (`direction-ap-reflow-pruned.html`), four: scenes 1–3 as above
(`ap-empty`, `ap-night-1280`, `ap-iot-1280`; the two window scenes
show the whole reflowed page with a dashed line where the 800 px window
ends) and the (i) button (`ap-about`), which carries what AO's scenes
4–6 would have said.

## The calls, with a recommendation each

1. **Small windows.** AO scale to fit; AP reflow and scroll.
   Recommend AP: a scaled poster is unreadable below about 1100 wide
   and scales the type with it, while a reflowed page keeps the words
   their size and only the band gets narrower.
2. **Rail and tabs.** AO build the three pages; AP remove them until
   their APIs exist. Recommend AP for this round: the audit log has no
   read API and settings has no read API, so two of the three pages
   would be drawn against nothing; Visitors can come back first, with
   its own round, once `/api/visitors` has a page to feed.
3. **The empty install.** One proposal, shared.
4. **Inert pills.** One proposal, shared.
5. **Naming and the glyph.** One proposal, shared.

## Data story

The round-6 and round-7 story, unchanged. Quiet day Sat 5 Sep 22:04:31;
the sweep night Fri 12 Sep (203.0.113.42 walking all four canaries,
198.51.100.7 on canary-iot :445 every twenty minutes); canary-iot deaf
on telnet after the 04:00 self-test. New for the empty install: Mon 10
Aug, the day the admin first signs in, nothing enrolled. Lanes lan, srv,
iot, guest; admin avery. Version on the about sheet: birdcage 0.2.0 and
an image digest, both invented.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png`. Eleven
shots, all inspected. capture.mjs sizes the viewport to each scene
before shooting it, since the reflowed scenes are taller than 1000 px
and a tall element shot changed the fallback font mid-file. Fixes this
round: the window label collided with the centred footer in scaled
scenes, so the scene tag moved to the top and the label was folded into
it, then shortened to one line to clear the tab row; AP's fold label
overlapped the state-history row and moved into the left margin,
sideways; the about sheet shared a baseline with the legend; the raw
lines block ran into the next event row; the settings page had a gap
under the facts.

## Owner verdicts

- 2026-11-24, answer 84 (small windows): "Reflow". The dashboard reflows and scrolls on windows under 1600x1000 (AP's layout). AO's scale-to-fit is dropped for this call. The rail-pages call (85) and the shared proposals (86) are still open.
- 2026-11-24, answer 85 (rail and tabs): "85a". Visitors, Audit log and Settings leave the rail and tabs until each has a read API; Visitors returns first, with its own round. AP accepted for this call; AO's three pages are dropped and stay as feature ideas for those rounds.
- 2026-11-24, answer 86 (the shared proposals): "86a". The empty install, the pills and the naming are accepted as drawn.
- Round 19 is ratified as AP: reflow, the cage pruned, plus the shared proposals. The build ports from `direction-ap-reflow-pruned.html`. Recorded in `docs/adr/0018-dashboard-reflow-and-pruned-chrome.md`.
