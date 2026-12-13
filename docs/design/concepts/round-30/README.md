# Design round 30 — the cage page when its own figures fail (#282)

Date: 2026-12-05. One direction, BB "say it where it failed", four states.

## The problem

If anything throws while the cage page works out what to show, the page
stays on `listening for the cage…` with no error, for every operator, until
the cause goes away (#279, finding S-F1b). It has happened twice; a service
name with pattern characters was one way in (S-F1, fixed on its own). A
failed network read already has its line, `the cage is not answering ·
retrying in 30 s`. A failure in the page's own working-out has nothing.

## The decision

Two levels, so that a failure hides as little as possible. Birdcage is a
security dashboard: a line that blanks the whole page would let whoever can
break the summary also hide the trace and the events.

1. **A figure fails** (the sentence, the top bar's count, the footer). Only
   that figure gives way. The trace, the canaries, the history and the
   events are drawn from the reading, not from the sentence, and stay.
2. **The page cannot be drawn** (anything else throws). One line where the
   sentence would be. The top bar, the rail, the storage line and the other
   pages keep working.

No new component and no new layout: the first level uses the sentence's own
two lines, the second the app's existing `state-line`.

## Format (owner 124a)

One file, `index.html`: one screen that works like the app, a switcher on
top, one state at a time, a `Check:` line per state. The switcher bar is
mock-up controls, not part of the design. The address is `#<state>`; left
and right arrows step through the states.

## The ratified base, carried forward

Round 29 (BA), by executing its generator: the chrome, the cage page, the
storage item and line, every style and word. The data story is unchanged:
avery, the sweep night of Fri 12 Sep, 203.0.113.42 walking four canaries;
state 4 borrows round 29's "getting close" storage state (86% of 20 GB) to
show the storage line surviving. Existing tokens only: amber is `--now`.
No data palette changes, so there is nothing for the dataviz validator.

## The states

| # | State | Where the sentence is | Top bar | Below |
|---|---|---|---|---|
| 1 | As it is today | the red sentence | `LIVE · 4 canaries ⚑ 1 · 4 visitors` | trace, canaries |
| 2 | Summary fails | the two lines below | unchanged | unchanged |
| 3 | Summary and count fail | the two lines below | `status not worked out` | unchanged |
| 4 | Page cannot be drawn | the one line below | unchanged, storage line too | nothing |

## Exact words

Level 1, in the sentence's place (`.hero`, then `.sub`):

- `The summary could not be worked out.` in amber (`--now`), the hero's size
  and weight otherwise.
- `Everything below is still live. The summary is tried again with each
  reading.`

Level 1, in the top bar, in place of the count, flag and visitors link, in
the grey of `no data yet` (`.status .dim`): `status not worked out`.

Level 2, the `state-line`, lower case like its siblings:

- cage page: `the cage page could not be drawn · retrying in 30 s`
- any other page in `main` (a canary's, visitors, settings), decided here
  without a drawing, same place and style: `this page could not be drawn ·
  retrying in 30 s`

## Build notes

Each figure fails alone:

- **Sentence** (`computeSentence`) throws: the two level-1 lines replace the
  hero and the sub. The group line above them stays as worked out. The
  footer shows nothing, so no summary sits under "could not be worked out".
- **Count** (`computeStatus`) throws: the top bar says `status not worked
  out`; the range chips, mail, storage item and account menu stay. The group
  line then takes its quiet form (`the cage · fri 12 sep · 22:04:31`), which
  is what it already does with no status.
- **Group line** throws: it reads `the cage`.
- **Footer** (`computeFooter`, `canaryFooter`, `visitorsFooter`) throws: the
  footer is empty. No headline; it is logged.
- **Anything else in `main`** throws while drawing (a tile, the trace, the
  events, a child page): level 2. The safety net wraps what fills `main`,
  not the shell, so the top bar, rail, storage line and about sheet are
  outside it.

**Detail line** (owner, 2026-12-05: "give as much info as possible,
safely"). Under each failure line, one small line, mono, dim (`.fd`, 10.5 px,
`--ink-3`), with `copy details` at its end as an underlined link-style button
(the `.lk` of the storage band's `hide`):

`summary · TypeError · computeSentence index-B3x9.js:1:20412 · birdcage 0.2.0 · since 22:04:31`  `copy details`

- Part: `summary`, `count`, `footer` or `page` (fixed words).
- Kind: the error's name if it is one of `Error`, `TypeError`, `RangeError`,
  `SyntaxError`, `ReferenceError`, `URIError`, `EvalError`,
  `AggregateError`; anything else reads `Error`.
- Where: function name and file:line:column of the first stack frame, shown
  only when the name matches `^[\w$.<>]{1,60}$` and the file's last path part
  matches `^[\w.-]{1,80}$`; otherwise left out.
- Version: the server's stamp the page already shows in "about", only when it
  matches `^[\w.+-]{1,40}$`.
- Since: when this failure was first seen, in the page's usual clock form.

State 3 draws one detail line per failed part, where each sits: `summary`
under the second line, `count` under the top bar's `status not worked out`.
The example values are made up for the drawing.

Never on the page: the error's message. It can quote the input that broke it,
and that input can be text a canary sent (JSON, date, language and pattern
errors all quote their input); shown in the dashboard's own voice, that is a
way to put words in birdcage's mouth (S-F1's did).

`copy details` puts the whole report on the clipboard: part, kind, full
message, full stack, version and time, under a first line that reads
`birdcage failure report (the message may contain text sent by a canary)`.
If the clipboard is refused, the button reads `could not copy · see the
browser console`. The same report still goes to the console once per distinct
failure.

Screen readers: the level-1 pair sits in one wrapper with `role="alert"`;
the level-2 line has `role="alert"`, like `SETTINGS_REFUSED`. The node stays
the same node across readings while the failure lasts, so it is announced
once, not every 30 seconds. The top bar is already `role="status"`; its new
words need nothing more.

Logged: `console.error('birdcage: <what> failed', error)` with the error
object, where `<what>` is `the summary`, `the status`, `the group line`,
`the footer` or `the page`. Once per distinct what-and-message until it
changes or clears, not once per reading. Nothing is sent to the server.

Recovery, no reload needed:

- Level 1: the figures are worked out again from every reading (the 30 s
  poll, a pushed event, a range change). The moment one succeeds, its normal
  form is back and the alert is gone.
- Level 2: while the line shows, each new successful reading, a range change
  and a navigation try the drawing again. A reload works too.
- A failed network read is not this state and keeps its own lines.

Style: one new rule, `.hero .w { color: var(--now) }`. The state-line needs
none.

Suggested mechanism, the builder's to confirm against Svelte 5.59: wrap each
`compute…` call in a small helper that catches, logs once and returns a
failed marker; put a `<svelte:boundary>` round the content of `main` with a
`failed` snippet, and call its `reset` when a new reading lands while it has
failed. Not checked by running: whether the boundary catches a throwing
`$derived` read outside it, which is why the figures get their own catch.

## Tests the build needs

Written from this README by a different agent than the builder. Component
tests on `App.svelte`, making the named function throw with `vi.mock`:

1. Sentence throws: `main` holds both level-1 lines inside one
   `role="alert"`; the tiles and events are drawn; no `listening for the
   cage`; the top bar's count and the rail are there; the footer is empty.
2. Then a reading where it does not throw: the sentence is back, no alert.
3. Two failing readings in a row: the alert is the same node, and
   `console.error` was called once, with the thrown error.
4. Count throws: `status not worked out` in the top bar; range chips, mail,
   storage item and account menu present; the page draws; group line in its
   quiet form.
5. Footer throws: empty footer, page otherwise normal, no alert, one log.
6. A child (`Tiles`) throws while drawing: the level-2 cage line with
   `role="alert"` in `main`; top bar, rail and storage line present; the
   visitors and settings pages open and draw; back on the cage it tries
   again.
7. Level 2 clears on the next reading once the child stops throwing.
8. The thrown message (`Error('<b>call 555 0100</b>')`) appears nowhere in
   the document, at either level.
9. A canary page whose child throws shows the `this page…` line.
10. The detail line shows part, kind, place, version and time for a thrown
    `TypeError`.
11. A thrown error whose message, name and stack carry a marker sentence: the
    marker is nowhere in the document; the name reads `Error`; the place is
    left out.
12. `copy details` writes the report, marker included, under the warning line;
    a refused clipboard shows the fallback words.
13. The detail line's element stays the same across readings, and `since`
    does not move.
14. The S-F1 test (`App.servicename`) and `reflow.css` still pass.

No pixel shot: after S-F1 no fixture data makes a figure throw, and data
that did would be a defect to fix, not a scene to keep.

## 1280 wide

No separate drawing: nothing differs. Below 1600 the head is in the flow
(ADR-0018) and these lines are shorter than the ones they replace. The
longest, the level-1 second line, is 708 px in the 1600 shot; a 1280 window
leaves 1146 px. The level-2 line is 502 px.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<state>.png`, the whole window
with the switcher, 1600 wide, scale 1. Four shots, every one looked at.

Changed after looking: the level-1 headline was plain white, which at a
glance is what a quiet night's sentence looks like; it is amber. State 2
first showed a bare `the cage` group line; it keeps the full line, since
only the sentence failed there. Checked: no line wraps or touches the trace;
`status not worked out` fits beside the mail item; in state 4 the line sits
clear of the storage line.

## Still open for the owner

1. Amber headline or plain. Drawn amber.
2. Whether a failure is also sent to the server's log (a new route).
3. Keeping the rest of the page (level 1) or one line for every failure.

Recommendations and what was checked are in the note on #282.

## Owner verdicts

None yet.
