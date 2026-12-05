// The switches and vi.mock factories for the #282 tests. No App import here: the factories load this file while App is loading.
/** The switches the mocked functions read; a test sets one to an Error to make that call throw. */
export const fails: Record<'sentence' | 'status' | 'footer' | 'canaryFooter' | 'visitorsFooter' | 'tiles' | 'canaryPage', Error | null> = {
  sentence: null, status: null, footer: null, canaryFooter: null, visitorsFooter: null, tiles: null, canaryPage: null,
}
export const resetFails = () => { for (const k of Object.keys(fails) as (keyof typeof fails)[]) fails[k] = null }

function wrap<T extends (...a: never[]) => unknown>(real: T, key: keyof typeof fails): T {
  return ((...a: never[]) => { if (fails[key]) throw fails[key]; return real(...a) }) as T
}
// Factories for vi.mock (each test file calls them; vi.mock itself must sit in the test file).
export const sentenceMock = (a: Record<string, unknown>) => ({
  ...a, computeSentence: wrap(a.computeSentence as never, 'sentence'), computeStatus: wrap(a.computeStatus as never, 'status'), computeFooter: wrap(a.computeFooter as never, 'footer'),
})
export const canaryFooterMock = (a: Record<string, unknown>) => ({ ...a, canaryFooter: wrap(a.canaryFooter as never, 'canaryFooter') })
export const visitorsMock = (a: Record<string, unknown>) => ({ ...a, visitorsFooter: wrap(a.visitorsFooter as never, 'visitorsFooter') })
/** A Svelte component that throws while `fails[key]` is set and otherwise is the real one. */
export const componentMock = (a: { default: (...x: never[]) => unknown }, key: keyof typeof fails) => ({ default: wrap(a.default, key) })

