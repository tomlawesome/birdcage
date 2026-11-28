# Round 24: how the shock spreads

Issue #266 (smoother door shock). 2026-11-28.

One page: **AW, how the shock spreads** (`direction-aw-shock-spread.html`).
It is round 22's page, the door as built in #261, with a choice of how
the shock spreads out across the bars, bottom right.

Round 23 smoothed the wrong thing. The owner's verdict on it, which this
round answers:

> The original feel was fine, but the way the shock propogated felt
> 'laggy' to a human. The style was good, the smoothness to human
> perception was not

## The ratified base, carried in unchanged

Round 22, as ratified in ADR-0017 and built in #261. That includes the
shock's style: the bars thrown about, white-hot then red, the sparks and
embers, every signal in flight stopped and cut, the cage dark for a
moment, the bars flickering back on, the form's light dipping. None of
that is redrawn here.

## Why it reads as laggy

As built, a bar turns red from top to bottom the moment the front
touches it. The bars are 46 px apart and the front moves 43 px in one
frame of a 60-a-second screen. So the red crosses the cage as whole bars
switching on, one bar a frame, in about twelve steps, with a hard edge.
Nothing moves between the steps, which is what a low frame rate looks
like. If the browser drops a frame, two bars switch at once.

The shaking does spread as an oval, but it arrives at full strength at
its edge, so it has a hard edge too.

## What a frame costs

The second cause is real lag. As built, a bar in the shock is a jagged
line of about 300 points, drawn four times over: its own light, its
colour, the red glow, the red. Drawing a frame in the middle of the
shock took 5 to 8 times as long as a frame at rest. A browser that
cannot keep up drops frames exactly while the shock spreads.

The two new settings draw the same picture for a little less work. A
bar in the shock is drawn twice instead of four times: the glow, then
one line with its light, its colour and the red folded into that line's
colours. A shock frame then took a tenth to a fifth less time than as
built, still about 5 times a resting frame. A cheaper glow with a
quarter of the points halved the cost but showed as a second, smudged
line beside each bar, so it was dropped: the style stays.

So this round fixes what the eye is given to follow, and only trims the
drawing. If the live page still stutters on a real screen, the drawing
cost is the next thing to cut, in the build.

`node cost.mjs firefox` and `node cost.mjs chromium` print the figures.
They were taken on a busy machine with no graphics card, in Firefox and
Chromium, 200 ms and 400 ms into the shock. Only the ratio means
anything. Whether it is smooth on a real screen is for the owner's eye:
it is not checked here.

## The three settings

- **As built** (`?spread=now`). Round 22's, untouched, to compare.
- **Soft edge** (`?spread=even`). The same speed. The front is a circle,
  and a soft edge runs 150 px ahead of it. Red, heat and the shaking
  grow in through that edge, at each height on each bar. Three or four
  bars are part-way in at any moment, and the edge slides along each
  bar, so the eye has something moving on every frame. Each point is at
  full strength at the same moment as built, and the strike is at full
  strength in the first frame: the soft edge adds nothing to the wait.
  The red glow behind the bars grows with the front instead of
  appearing whole.
- **Soft edge, easing out** (`?spread=ease`, the page's default). The
  same, and the front is quick off the posts and slows as it goes: the
  far corners in 0.55 s instead of 0.33 s. The draining of the red and
  the light coming back are a quarter of a second later to match.

## Looking at it

Served from the design host; the links go to the owner in chat.
`index.html` has a link for each setting and the photographs.

Leave the password empty and press Enter. Press Enter again to replay.
Bottom right, **speed · quarter** plays it slowly.

`node shot.mjs` retakes `shots/`: one strip for each setting, eight
moments from 20 ms to 0.6 s, each a fresh run stopped at that moment.
Stills cannot show smoothness. They were taken to catch things drawn
wrong, and all 24 frames were looked at.

## For the build

Port the picked setting from this round's `bars.js`: the `SPREAD`
branches (`arr`, `reach`, `edge`, `redAt`, and where they are used) and
the lighter drawing (`LEAN`, `merged`, and the one-line branch of the
red overlay). The still frames of the door do not change, so the door
pixel check moves to this round's page only for its address.

## Owner verdicts

2026-11-28, asked which spread to build, the owner answered "as built",
then, asked what that meant:

> I meant this morning it doesnt seem to feel laggy, and I felt as built
> seemed the best

- **As built: kept.** Nothing is built from this round. ADR-0017
  decision 9 stands as it is.
- **Soft edge** and **Soft edge, easing out: dropped.**
- #266 (smoother door shock) is closed with no change to the app.
