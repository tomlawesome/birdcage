# Round 22: the shock, and a calmer cage

Issue #261 (sign-in door motion). 2026-11-27.

One page: **AU, door motion** (`direction-au-door-motion.html`). It is
round 21's page with three things changed, each on the owner's verdict
of round 21 (quoted in that round's README).

Numbered 22 and lettered AU: it was made as round 20, page AP, and
renumbered before it merged, for the reason given in round 21's README.
Issue #261's notes and the commits made before the renumbering say
round 20 and AP for this round.

## What changed, and why

1. **The shock is rebuilt.** Round 21's was a red colour running over
   bars that otherwise did nothing: "a tedious colour burst over the
   existing UI". Now the cage itself takes the hit.
2. **Signals are sparser.** "The current animation by default is too
   frequent, it should be a bit sparser. Not too much though."
3. **Some signals run down.** "It would be cool if some of the signal
   went in the other direction."

Everything else is round 21's, unchanged: arriving, screen to screen,
the beads while waiting, entering, signing out, expiring.

## The shock

A refused sign-in. Times are from the moment the answer comes back, at
full speed.

- **0 s. The strike.** Both posts are hit at the button's height, where
  the beads set off. They go white-hot. A spark jumps from each post to
  the first bar. The form's light dips twice and the form is knocked a
  few pixels sideways. The refusal words arrive as before, in ink.
- **0 to 0.3 s. The front.** It spreads outward from that point on both
  sides, as a growing oval. A bar is thrown about as the front reaches
  it, hard enough to cross its neighbours, and turns white-hot, then
  red. Red light blooms behind the bars and reaches in between the
  posts, behind the form.
- **Every signal in flight is stopped** where it is as the front reaches
  it, cut like a signal the cage has caught, and mends as those do.
- **Sparks** jump between neighbouring bars across the cage for the
  first half second, and throw embers that fall and go out.
- **0.3 to 0.9 s. The tremor.** The whole cage is red and shaking; the
  shaking dies away.
- **0.6 to 1.5 s. The red drains** from the far edges back to the posts,
  which go last and return to amber.
- **0.9 to 2.3 s. The cage is dark.** The shock has knocked its light
  out: the bars are dim and nothing runs. Then they flicker back on,
  the bars nearest the posts first, and signals start again.

Nothing crosses into the form: the posts only quiver. The words are
never red (ADR-0017 decision 8). It happens once per refusal and is the
only thing on the door that flashes; with reduced motion there is no
shock at all.

`?refused=quiet` leaves the bars alone, for comparison (round 21's
quiet refusal).

## Sparser signals

The time between one signal setting off and the next:

| control   | on average | at least |
|-----------|-----------:|---------:|
| as now    | 1.0 s      | 0.35 s   |
| sparser   | 1.5 s      | 0.5 s    |
| sparsest  | 2.0 s      | 0.7 s    |

The page opens on **sparser**: about two signals in view at a time
instead of three. The share caught (27%) is unchanged.

## Signals that run down

Three in ten set off from the top and run down. Everything else about
them is the same, upside down: the disturbance trails above the head
instead of below, and a caught one is cut and mends the same way.

## What this changes outside the round

- ADR-0017 decision 5: red would also mean the cage refused a sign-in.
- ADR-0017's numbers for how often signals set off, and a new line for
  direction.
- The resting door no longer matches round 18 frame for frame, by
  design. The pixel gate's still frames need new baselines in the build.

## Looking at it

Bottom left steps through every screen. Bottom right: **motion** (today
/ proposed), **speed** (full / quarter), **refusal** (shock / quiet),
**signals** (as now / sparser / sparsest). The forms work: any password
is accepted, an empty one is refused.

`node shot.mjs` retakes `shots/` from the design host. Transitions are
played at quarter speed and photographed eight times; a caption is
roughly the time at full speed. The shock is too quick for that: each of
its frames is a fresh run stopped at that moment, so the sparks differ
from frame to frame and the form's dip and knock, which are over in
0.3 s, do not show. `9-density` is the resting door at each density;
`9b-directions` is four frames 0.4 s apart with a signal going each way.

Not checked: Firefox (the photographs are Chromium), and how smoothly
the shock draws on a real machine. The host was too busy to time it.

## For the build

Round 21's notes stand (hold the door until the dashboard has data;
keep the dashboard drawn until the close has finished; the dark is
painted on the bars' canvas). Added:

- The shock's glow is a wide faint stroke under each bar, not a canvas
  shadow: a shadow on every bar is too slow.
- A bar the shock has not reached, or has left, is drawn as a straight
  line.

## Open for the owner

- The shock: is this it?
- Signals: sparser, or one of the other two?
- The rest of the motion, carried from round 21: still open.

## Owner verdicts

2026-11-27, on the round as shown:

> Yes! Now that's good.

- The shock: ratified (answer 4a). Recorded as ADR-0017 decision 9.

Then, the same day:

> Sparsest, and some in the other direction?

- Signals: **sparsest** (answer 5b). The page still opens on sparser,
  as the owner saw it; the build uses `?pulses=sparse`.
- Direction: three in ten run down, as shown.
- Both recorded in ADR-0017 decision 3.

And:

> 2a sparsest

- The rest of the motion (arriving, screen to screen, waiting, entering,
  signing out, expiring): **build it as shown** (answer 2a). ADR-0017
  decision 10.
- Sparsest, confirmed.
