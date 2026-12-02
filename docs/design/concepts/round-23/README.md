# Round 23: the shock, smoother

Issue #266 (smoother door shock). 2026-11-28.

One page: **AV, the shock, smoother** (`direction-av-smoother-shock.html`).
It is round 22's page with a choice of shock, bottom right. Asked for by
the owner on the door as built in #261: "Also the shock on that door
needs to be smoother".

## The ratified base, carried in unchanged

Round 22, as ratified in ADR-0017 and built in #261: sparsest signals
with about three in ten running down, the beads while the server is
asked, screen to screen, arriving, entering, signing out, expiring. When
the shock plays is unchanged too: on a refused sign-in, never when motion
is reduced. Only how the shock moves is open.

## What was rough

Read off round 22's `bars.js` and `motion.css`:

- The bars are thrown to a new random place 22 times a second, with
  nothing in between, in 12-pixel blocks down each bar.
- The sparks are redrawn at random 30 times a second and cut on and off.
- The bars' light comes back as an on-off flicker.
- The red arrives in 30 ms and leaves on a straight line.
- The form's light and place step through eight hard values in 0.6 s.

## The three settings

Same strike in each: both posts at the button's height, the form's
light dips, the refusal words arrive in ink, every signal in flight is
stopped and cut, the cage's light goes out and comes back, the posts
last to lose the red.

- **As built** (`?shock=now`). Round 22's shock, untouched, to compare.
- **Softened** (`?shock=soft`, the page's default). The same shock with
  nothing stepped. The bars are thrown as far, but writhe from one place
  to the next on a curve. The red eases in over 80 ms and eases out.
  Sparks swell and fade, about twice as long, and their kinks drift. The
  light dips under the red and swells back with a slight tremble. The
  form dips once and sways three times, each swing eased.
- **Ripple** (`?shock=wave`). A different shock. One ripple runs out from
  the strike at half the speed. Rings 300 px apart pass through the
  bars, bending each one side to side as they go, about a second to come
  to rest. The red spreads as a circle with a white-hot ring on its
  edge. No sparks; embers are shed as the ring passes. The light swells
  back with no tremble. The form dips once, with a single nudge.

Softened and ripple also draw the red glow as wide soft lines instead of
blurred shadows, which is less work for the browser on each frame.

## Looking at it

Served from the design host; the links go to the owner in chat.
`index.html` has a link for each setting and the photographs.

Leave the password empty and press Enter. Press Enter again to replay.
Bottom right, **speed · quarter** plays it slowly.

`node shot.mjs` retakes `shots/`: one strip for each setting, eight
moments from 40 ms to 1.9 s, each a fresh run stopped at that moment.
Stills cannot show smoothness. They were taken to catch things drawn
wrong, and all 24 frames were looked at.

## For the build

Port the picked setting from this round's `bars.js` (the `SHOCK`
branches) and `motion.css` (`zap-soft` or `zap-wave`). The still frames
of the door do not change, so the door pixel check moves to this round's
page only for its address.

## Owner verdicts

2026-11-28, on the live pages:

> The problem was the smootheness of the way the shocks expand out across
> the lines

> Ripple is cool but no, it's the wrong look. Softened is alright, but it
> solves the wrong problem. The original feel was fine, but the way the
> shock propogated felt 'laggy' to a human. The style was good, the
> smoothness to human perception was not

- **Softened: dropped.** It smooths how the bars shake, which was not the
  complaint. Nothing carried forward.
- **Ripple: dropped.** The wrong look. One thing is carried into round 24:
  colouring each bar height by height, so the front shows as a circle
  crossing the bars instead of whole bars switching on.
- **As built: the style stays.** What is to change is how the shock
  spreads out across the bars. That is round 24.

Nothing is built from this round.
