# Design round 31 — keep for, the states round 25 left out (#49 "Screen")

Date: 2026-12-05. AX, more scenes; no new letter. Drawn quickly; first look.

Round 25 ratified the keep-for section at rest and lowering alerts. This
round draws what the build also needs, with the same row, field, `keep for
good`, `cancel` and pill, on round 29's settings page (storage row included).
No new component or colour; one new rule, the ticked form of `keep for good`.

States (`index.html#<id>`): `rest` and `lower` (ratified, for comparison);
`raise` (plain `save`, nothing removed); `good` (ticked, the limit still
applies); `good-rest`; `refused` (`Type a whole number of days, from 1 to
3650, or choose keep for good.`); `history` (lowering); `saved`; `host`
(fixed by `BIRDCAGE_ALERTS_KEEP_DAYS`, no `change`).

Not yet checked against the server: the 1 to 3650 range, and whether an
environment variable overrides a saved value. Shots: `good` and `refused`
looked at; the rest not yet.

## Owner verdicts

None yet.
