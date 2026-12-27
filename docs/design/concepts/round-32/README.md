# Design round 32 — phone alerts (#60)

Date: 2026-12-27. One direction, BC "a fourth section and a band", thirteen
states. Approved by the owner on 2026-12-27; not built yet.

## The problem

Birdcage is to send an alert to a phone, through ntfy and, if set up,
Apprise. Admins need to see whether each channel is on, whether its last
alert got through, and to try it. While sending fails they need to be told
on every page. ADR-0021 fixes the settings page at three sections, and the
band under the top bar has only ever carried storage, so both need a
drawing before the build.

## Format (owner 124a)

One file, `index.html`: one screen that works like the app, a switcher on
top, one state at a time, a `Check:` line per state. The switcher bar is
mock-up controls, not part of the design. The address is
`#<state>/<page>`, with `/1280` or `/phone` added for a narrower window;
left and right arrows step through the states. `Page` flips between the
cage and settings; the rail's links and the band's `settings` work too.

## The base: the built screens, frozen

Earlier rounds carried the last mock-up forward. This one starts from the
build instead, so that only the new parts differ from what runs today.
`base/` holds the cage page and the settings page as the app drew them at
`efda5d77` (fixture scene `ax-password`: avery, the sweep night of Sat 12
Sep, 203.0.113.42 walking four canaries; round 28's people and keys), each
in three storage states (plenty of room, 86% full, over the limit), and the
app's own style sheet. `base/snap.mjs` made them: it runs the real
frontend in fixture mode and saves the page it drew. It needs a frontend
checkout with its packages installed and fixture mode's storage answer
made settable by `?stg=`; that one-line change lived in a scratch copy and
is not committed.

`gen.py` adds the new section and the new band to those pages with the
build's own class names. New styles are twelve lines (`CSS32` in `gen.py`),
existing tokens only: amber is `--now`. The app has one theme, dark; there
is no light one to draw. No data palette changes, so there is nothing for
the dataviz validator.

## What is drawn

**Settings, a fourth section, `phone alerts`, after `keys`.** One row per
channel in the kit's row shape, as people and keys use it: the name, a
pill (`off`, `on`, or `failing` in amber), then the facts in the keys'
small type (`ntfy.example.com · topic birdcage-alerts · last alert accepted
21:40`). A channel that is off says which settings turn it on. A failing
channel says since when, why, and how many alerts were dropped in the last
24 hours, in ink above the facts. The last row says what sends an alert, at
the left, and has `send a test alert` at the right; the answer appears
under the sentence.

**The band while sending fails.** The storage band's own markup, amber,
under the storage band when both show, with `settings` at its right end
except on the settings page, and no `hide`.

## The states (`index.html#<id>`)

| # | id | What it shows |
|---|---|---|
| 1 | `off` | both channels off |
| 2 | `new` | ntfy on, nothing sent yet |
| 3 | `ok` | ntfy on, the last alert accepted |
| 4 | `failing` | ntfy failing, two alerts dropped; the band |
| 5 | `one-of-two` | ntfy failing while Apprise delivers |
| 6 | `both` | both on, both failing |
| 7 | `test-sending` | the test while it is being sent |
| 8 | `test-accepted` | the test accepted |
| 9 | `test-failed` | both on: ntfy accepted, Apprise refused |
| 10 | `test-wait` | pressed again inside the 10 seconds |
| 11 | `no-address` | no `BIRDCAGE_PUBLIC_URL` on this server |
| 12 | `with-storage` | the amber storage band and this band |
| 13 | `with-storage-over` | the red storage band and this band |

## Exact words

Rows. `<when>` is as `formatSince` writes it: `14:02` today, else
`Thu 10 Sep`.

- Off: `Set it up with BIRDCAGE_ALERTS_NTFY_URL, BIRDCAGE_ALERTS_NTFY_TOPIC
  and BIRDCAGE_ALERTS_NTFY_TOKEN_FILE on the host.` Apprise:
  `Set it up with BIRDCAGE_ALERTS_APPRISE_URL and BIRDCAGE_ALERTS_APPRISE_KEY
  on the host.`
- On, facts: `<host> · topic <topic> · no alert sent yet`, or
  `… · last alert accepted <when>`. Apprise has the host only.
- Failing: `Failing since <when>: <sentence>.` then, if any,
  `<N> alerts dropped in the last 24 hours.` (`1 alert`). The facts stay.
- Last row, left: `An alert is sent when a deploy token is used a second
  time.` Right: `send a test alert`; while sending, `sending…`; with no
  channel on, `Nothing to test: no channel is set up.` and no verb.
- Test answers, one line per channel that is on:
  `ntfy: Accepted by the server; check your phone.`,
  `Apprise: The user name or password was refused.` (`role="alert"`).
- Inside 10 seconds: `Wait a few seconds, then try again.`
- No public address: `Changes are off on this server until
  BIRDCAGE_PUBLIC_URL is set. birdcage alerts test on the host still works.`

Band:

- One channel failing: **`Phone alerts to ntfy have been failing since
  <when>.`** `<Sentence>.`
- Both failing: **`Phone alerts have been failing since <the earlier
  when>.`** `ntfy: <sentence>. Apprise: <sentence>.`

## Changed from the proposal, and why

The proposal is section 6 of the build specification for #60.

1. **The band names the channel, and reads "have been failing since".**
   The proposal's `Phone alerts are failing since 14:02` is also what it
   would say while the other channel still delivers, which overstates the
   fault (state 5). "Are failing since" is not English.
2. **A state pill on each row** (`off`, `on`, `failing`). The proposal put
   the state in a sentence; the page's other rows carry state in a pill, and
   three rows of prose could not be told apart at a glance. The word `Off.`
   at the start of the set-up sentence went with it.
3. **The facts are one line in the keys' form**, lower case with middots,
   instead of separate small sentences (`No alert sent yet.`).
4. **The test verb sits at the right of a last row**, as `change` and
   `revoke` do, not alone at the bottom left where only `+ add` verbs live.
   First drawn at the bottom left: its answer then sat between the verb and
   the next sentence and belonged to neither.
5. **A sentence saying what sends an alert**, new. Nothing else on the
   screen says what the phone would get.
6. **Failed test answers start with a capital**, as accepted ones do.
7. **A second sentence when there is no public address**: the command on
   the host still works, and the screen was otherwise a dead end.
8. **A state the proposal did not list**, one of two failing (5).

Kept as proposed: the section last, so the three drawn ones do not move;
the band's place under the storage band, amber, admins only, no `hide`;
`settings` left out on the settings page; no disabled button.

## Build notes

- Two bands need one new rule so they touch (`.ntc + .ntc`, and the same
  after a red storage band): the band's own margins leave a 20 px gap.
- A red storage band sits outside the amber status region, so the phone
  alerts band needs a status region of its own after it to stay under it.
- A failed test counts as a failed send (specification 5.2), so state 9
  shows the row and the band following at once.

## Capture

`python3 gen.py`; `node capture.mjs [out dir]`. 31 shots, 1600 wide, scale
1, the whole window with the switcher: every state on the settings page,
the cage page for the six states with a band, ten of the main ones in a
1280 window, two at 390. All were looked at. No page error and no request
outside the file.

Fixed after looking: the test verb and its answer (change 4). Checked:
every band is one line at 1600 and at 1280 except the red storage band at
1280, which wraps as it does today; the longest set-up sentence is one
line in the 812 px column; nothing collides at 1600 or 1280.

**390 wide is not a scene the owner can judge.** The cage and settings
pages have no phone layout: the reflow check stops at 1280, and at 390 the
top bar, the tiles and every settings row already collide in today's
build. The switcher's `Phone 390` shows that with the new parts in it and
says so. The band itself wraps cleanly there; the section is as cramped as
the three above it.

Not checked: a real phone; a screen reader; the words against a running
server, since none of this is built.

## Owner verdicts

- 2026-12-27, answer 64a: build it as drawn, including the line "An alert is
  sent when a deploy token is used a second time."
