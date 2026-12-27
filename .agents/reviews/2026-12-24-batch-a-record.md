# Batch-a audit record, the shared passkey browser file and the image label

- Review issue: #352, the v0.3.0 review. Bug bar: the standing rule (severity scale v2), stamped 2026-12-24; no release exceptions.
- Range: c9eb9438 (`batch-a` before the change) to 36bc316f. Three commits, 751 changed lines: gauntlet moves to v0.4.11, the browser code for passkeys uses gauntlet's shared file (`frontend/src/lib/passkey.ts`), and a check in `lint:go` keeps that copy the same as the one in the pinned gauntlet version (#343). Then !339, 1,011 changed lines: `build:images` labels each image with its commit, `stack.sh` and `poisoner-stack.sh` start printed commands through `printed_run`, and `build:isolated-base` also pushes the e2e helper (#351).
- Chunks: two. The first: the changed files, every caller of the passkey functions, the sign-in messages, and what changed between gauntlet v0.4.10 and v0.4.11. The second: !339's changed files, both stack scripts, the command printers, the image build, publish and release jobs, and the gate rules.
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| shared passkey file | function, safety, security | one review agent, not the author, on 0a8704fc | diff read in full; F1, F2 |
| image label and printed commands | function, safety, security | one review agent, not the author, on the change before its fixes | diff read in full; F3 to F9 |

- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| F1 | With a one-word https address passkeys are off, and the sign-in screen gives the wrong reason | Low | end users | misleading | some | 2 | judged | Low | | | | | | next | on #350 | | safety | documentation | missing | ui | |
| F2 | `birdcage auth reset` with the wrong key file gives advice birdcage has no setting for | Low | end users | misleading | hardly anyone | 2 | judged | Low | | | | | | next | on #350 | | safety | documentation | incorrect | server | |
| F3 | A Go test file is not gofmt-clean, so `lint:go` fails | Low | developers | broken | a little time +every_run | 2 | judged | Medium | Low | | | | | release | in !339 | read by the merger, sound | safety | build | incorrect | ci | |
| F4 | The export refusal tests cannot fail their suite | Low | developers | misleading | a user fault slips past | 2 | judged | Medium | Low | | | | | now | in !339 | read by the merger, sound | safety | test | incorrect | tests | |
| F5 | The statement numbers in two test headers have no source a reader can open | Low | developers | misleading | a little time | 2 | judged | Medium | Low | | | | | next | in !339 | read by the merger, sound | safety | documentation | incorrect | tests | |
| F6 | The extra-flag test does not cover the canary's own command | Low | developers | misleading | a user fault slips past | 2 | judged | Low | Low | | | | | now | in !339 | read by the merger, sound | safety | test | missing | tests | |
| F7 | The helper test does not check the helper's packages | Low | developers | misleading | a user fault slips past | 2 | judged | Low | Low | | | | | now | in !339 | read by the merger, sound | safety | test | missing | tests | |
| F8 | A test header does not state the rule it tests | Low | developers | misleading | a little time | 2 | judged | Low | Low | | | | | next | in !339 | read by the merger, sound | safety | documentation | missing | tests | |
| F9 | Five refusals and one exit status of `printed_run` have no test | Note | developers | misleading | none | 2 | judged | Low | Note | | | | | never | in !339 | read by the merger, sound | safety | test | missing | tests | |

- Counts: 9 findings by finder grade: 3 Medium, 6 Low. The ruling changed four grades: three Medium to Low, because only developers meet them, and one Low to Note, a test nobody wrote. All seven from !339 are fixed in it, the Note too. No sweep was run. Refuted: none. Regressions of an earlier audit's fix: none.
- Security: the address and site name passed to the browser are only normalised; no browser error text reaches the screen; the copy check quotes its paths. No finding. In !339 the reviewer tried to get an unlisted flag, value or image past `printed_run` and found no way; every refusal stops the run.
- Not checked by the reviewer: the whole web and Go suites, which run on the batch-to-`dev` merge request and must pass there. Before the release that carries this, someone signs in with a passkey and sets one up on a real phone (#343).
- Catch-up: !338, done after the first review and before !339; it brings only what `dev` already holds.

Audited-through: 67074cabd39ae30af32b188fe57ee15e393ef7eb
