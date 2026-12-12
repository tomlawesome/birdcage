// Vitest setup file, registered under test.setupFiles in vitest.config.ts.
//
// #277: Testing Library's waitFor and findBy... queries give up after 1 s
// by default. On a shared runner a lookup can take longer than that, and
// no test here asserts how fast anything appears, so the limit only has
// to stop a lookup that never succeeds: 10 s does that. A test that
// passes its own `timeout` keeps it.
import { configure } from '@testing-library/svelte'

configure({ asyncUtilTimeout: 10_000 })
