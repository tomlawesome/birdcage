# Design round 31 — keep for, the states round 25 left out (#49 "Screen")

Date: 2026-12-05. AX, more scenes; no new letter. Drawn quickly; first look.

Round 25 ratified the keep-for section at rest and lowering alerts. This
round draws what the build also needs, with the same row, field, `keep for
good`, `cancel` and pill, on round 29's settings page (storage row included).
No new component or colour; one new rule, the ticked form of `keep for good`.

States (`index.html#<id>`): `rest` and `lower` (ratified, for comparison);
`raise` (plain `save`, nothing removed); `good` (ticked, the limit still
applies); `good-rest`; `refused` (`Type a whole number of days, 1 or more,
or choose keep for good.`); `history` (lowering); `saved`; `host`
(fixed by `BIRDCAGE_ALERTS_KEEP_DAYS`, no `change`).

Checked against the server (2026-12-05): today the three periods are set
only on the host (`BIRDCAGE_*_KEEP_DAYS`; 0 keeps for good; up to 366000
days); no route saves them yet, so the build adds one. `host` follows the
usual pattern (Grafana, GitLab): a value set on the host locks the row.
Which wins when both exist is not in the specification; proposed here, the
host's. All nine shots looked at.

## Owner verdicts

- 8a (2026-12-05): raising keeps the sentence about storage filling early.
- 9a (2026-12-05, given as `(a`): after saving, one line in the row, gone at
  the next reading, as drawn.
