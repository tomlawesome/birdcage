# ADR-0017: The sign-in door is mikroview's, between cage bars

**Status:** Accepted (owner verdicts 2026-11-15 on #8: 24a, 25a, 26a);
amended 2026-11-27 on #261 (decisions 3 and 4: fewer signals, some
running down; decisions 5, 8 and 9: the shock)
**Date:** 2026-11-15
**Relates to:** #8 (sign-in), ADR-0016 (sign-in through gauntlet; its
decision 11 reuses mikroview's screens), ADR-0004 (the dashboard shell and
its palette), #189 (screens still waiting on mikroview).

## Context

ADR-0016 settled how sign-in works and that its screens are mikroview's.
It left what birdcage's door looks like. Eleven design rounds
(`docs/design/concepts/round-8` to `round-18`) tried corridors, glass and
live scenes; the owner set them aside for mikroview's own door with "a
slight birdcage twist", and chose the bars.

## Decision

The mock-up to build from is
`docs/design/concepts/round-18/direction-an-bars-all-screens.html` with
its `door.css`, `door.js` and `bars.js`. Build ports those files.

1. **The door.** Mikroview's sign-in: a centred column, the wordmark, two
   underlined fields, an outlined pill button `Enter`, then `or` and
   `Sign in with SSO` when SSO is configured. Mikroview's wording is used
   throughout, shortened. A refusal is ink text, never red, and never
   names another account.
2. **The bars.** Thin vertical bars fill the screen either side of the
   form. The two nearest the form are amber (`--now`) and take the place
   of mikroview's amber box round the wordmark. On entering, the two
   halves slide apart and the dashboard shows between them.
3. **Signals.** Coloured pulses run along random bars at uneven intervals,
   in the mock-up's four colours: lan blue, srv green, guest pink and the
   amber of `--now`. Behind a pulse the bar shows a sharp, irregular
   trace, like activity on the dashboard's lines; long spikes cross the
   neighbouring bars, and the two bars either side pick up a fainter trace
   of their own. Nothing crosses the amber bars into the form. Each bar
   also carries a faint drifting patch of colour (the shimmer).
   One sets off every two seconds on average and never less than 0.7 s
   after the last (round 20's `bars.js` with `?pulses=sparse`; round 18
   had one a second). Seven in ten climb from the bottom; three in ten
   start at the top and run down, the same thing upside down.
4. **Caught signals.** About one pulse in four stops part-way along: the
   bar is cut there, beats red, and mends within about three seconds.
5. **A new colour.** The cut uses red, `--caught: #ec4850`. This amends
   ADR-0004's "no new colour since": red means a signal birdcage stopped,
   or a sign-in it refused (decision 9), on the door only. It is never
   used for text.
6. **Nothing the cage has seen is shown before sign-in.** Every signal on
   the door is drawn from a timer, not from data.
7. **Screens**, all on the same door: sign in; refused; too many
   attempts; second-factor code (passkey and recovery code as
   alternatives); first run, with the setup code from the server log; add
   a second step (choose, prove it, keep the codes); session expired, over
   the dimmed dashboard.
8. **Reduced motion.** The bars are drawn still; no pulses, no slide, no
   shock.
9. **The shock.** A refused sign-in shocks the cage, once. The mock-up to
   build from is `docs/design/concepts/round-20/` (`bars.js`, `door.js`,
   `motion.css`); its README has the timeline. Both amber bars are struck
   at the button's height. A front spreads outward on both sides; each bar
   is thrown about as the front reaches it, hard enough to cross its
   neighbours, and goes white-hot, then red. Red light blooms behind the
   bars and reaches behind the form. Sparks jump between neighbouring bars
   and throw embers. Every signal in flight is stopped where it is and
   mends like a caught one. The form's light dips and the form is knocked
   a few pixels sideways. The red then drains back to the amber bars, the
   cage is dark for about a second, and the bars flicker back on, nearest
   the form first. Nothing crosses the amber bars into the form, and the
   refusal stays ink text (decision 1). It is the only thing on the door
   that flashes.

## Consequences

- The bars are a canvas, so their look is held by the pixel gate on still
  frames (`?t=N` in the mock-up draws a fixed moment), not by markup.
- With decision 3's change the resting door no longer matches round 18
  frame for frame: the gate's still frames are retaken from round 20 when
  #261 is built.
- Screens mikroview has not built stay on #189.

## Superseded

- Rounds 8 to 12 (the log, the doors, smoked glass, reeded glass, ribbons,
  the dome) and mikroview's door unchanged (AE): each round's README holds
  the owner's verdict.
- Round 14's sweep glint, round 15's passing light and ripple, and its
  smooth wiggle ("looks like something biological").
- The filled main button of answer 4a: replaced by mikroview's outlined
  pill when the owner chose mikroview's door.
- Round 19's refusals: the amber bars cut red ("horrible either way"), and
  the shock as a red colour running over bars that did nothing else ("a
  tedious colour burst over the existing UI").
