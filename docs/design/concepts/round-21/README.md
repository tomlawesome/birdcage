# Round 21: the door in motion

Issue #261 (sign-in door motion). 2026-11-27.

One page: **AT, door motion** (`direction-at-door-motion.html`).

Numbered 21 and lettered AT: it was made as round 19, page AO, and
renumbered before it merged, because the dashboard's round (#168) had
taken 19 with AO and AP, and the Visitors page's round (#257) 20 with AQ
to AS. Issue #261's notes and the commits made before the renumbering
say round 19 and AO for this round.

## The problem

The door is ratified when still (ADR-0017, round 18). How it gets from
one state to the next was never designed, and today most changes are a
cut:

- Arriving, signing out and a session expiring: the door is there in one
  frame.
- One screen to the next: a cut, and the wordmark jumps because the
  column is centred as a block.
- Waiting for the server: the button's words change to "Please wait…".
- Refused: the message is there in one frame.
- Entering: the bars slide apart while the whole door fades, and the
  form lingers over the dashboard for a third of a second. The dashboard
  it opens onto is still empty.

## Carried in unchanged

Everything round 18 ratified: `door.css` is round 18's file, `bars.js`
keeps its numbers, drawing and order of random draws. `node shot.mjs
stills` photographs every resting screen in both rounds and compares
them: the same, to a rounding step.

## AT: one idea

The bars never restart. The cage closes from the sides and opens to the
sides, and the two amber posts answer what the person does.

- **Arriving cold.** The posts rise first, the bars follow outward. The
  form is there from 0.14 s; it never waits for the bars (1 s).
- **Screen to screen.** The old form goes (0.11 s), the wordmark glides
  to its new place, the new form rises in. About 0.4 s.
- **Waiting.** The button dims and keeps its words. A bead of light
  climbs each post from the button's height until the answer comes.
- **Refused.** The words fade in, the form makes room, the password line
  flashes once. Ink, never red (ADR-0017 decision 8).
- **Refused, shock** (a variant, added on the owner's idea). As quiet,
  and red runs out from the posts through every bar, then fades back to
  the cage as it was. One flash, about a second, never repeated. Nothing
  breaks and the words stay ink. This would change ADR-0017 decision 5:
  red would also mean the cage refused a sign-in.
- **Refused, caught** (a variant, dropped; see the verdicts). As above, and the
  posts are cut where the bead had reached, beat red and mend, like any
  signal the cage stops. This would change ADR-0017 decisions 5 and 6:
  the posts would no longer be the one thing that never breaks, and the
  bars would show something that really happened before sign-in.
- **Entering.** The posts brighten, the form goes, the dashboard shows
  between the posts, then the halves part and take the dark with them.
  The eye sees it done in about half a second; 0.8 s in all.
- **Signing out.** The halves come in from the sides with the dark, the
  posts catch, the form rises. 0.56 s.
- **Session expired.** The same close, but the dark stops at four fifths
  so the dashboard stays, dimmed, as in round 18. Signing back in opens
  the same way.
- **Reduced motion.** Every change is a cut and the bars are still, as
  now.

## Looking at it

Bottom left steps through every screen. Bottom right: **motion**
(today / proposed), **speed** (full / quarter), **refusal** (quiet /
shock / caught). The forms work: any password is accepted, an empty one is
refused. The waits stand in for the server (about half a second for a
password, less for a code).

`node shot.mjs` retakes `shots/` from the design host: each transition
played at quarter speed and photographed eight times. A caption is
roughly the time at full speed; a photograph takes a moment, so it runs
a little late, and the pulses run slow while it does.

## For the build

- Entering: hold the door shut until the dashboard's first data has
  landed (with a cap), so it opens onto a filled dashboard. Today the
  fetch only starts once the door has gone.
- Signing out and expiring: keep the dashboard drawn until the close has
  finished, then clear it.
- The dark has to move with the bars, so it is painted on the bars'
  canvas rather than as the door's background.
- The pixel gate's still frames do not change.

## Open for the owner

- Is the motion right, taken as a whole?
- Refused: quiet, or the shock?

## Owner verdicts

2026-11-27, on the refusal, after seeing quiet and caught:

> I kind of like the idea of the whole cage getting a shock to red, and
> back to show the incorrect pass.

> 1b is horrible either way, 1a is a potential

(1a is quiet, 1b is caught.)

- **Caught: dropped.**
- **Shock: added to this round as a third refusal** for the owner to
  judge against quiet.

2026-11-27, on the shock as added, and on the resting door:

> Nah, not what I meant at all. All you did was a tedious colour burst
> over the existing UI. Also, the current animation by default is too
> frequent, it should be a bit spraser. Not too much though. And it would
> be cool if some of the signal went in the other direction

> So 3b, much strong, more depth, more supporting things going on than
> an inane colour flash

(3b was: keep the red shock, but change it.)

- **Shock as a colour wave: dropped.** Rebuilt in round 22.
- **Signals: sparser, and some running the other way.** Round 22.
- The motion as a whole: open, carried to round 22.
