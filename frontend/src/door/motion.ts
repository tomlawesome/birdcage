// What a door form tells the door while it talks to the server (issue
// #261 sections 3 and 4; round 20's door.js ask(), onward() and
// refuse()). Door.svelte provides it; a form rendered without a door
// gets one that does nothing.
import { getContext, setContext } from 'svelte'
import { kindOf, statusOf } from './messages'

/** A refusal: the server turned the attempt down. A 429, or a 401 of
 * any kind except the two that mean the sign-in timed out. */
export function isRefusal(err: unknown): boolean {
  const status = statusOf(err)
  if (status === 429) return true
  return status === 401 && kindOf(err) !== 'step-expired' && kindOf(err) !== 'sign-in-required'
}

export interface DoorMotion {
  /** A request is going to the server: beads climb from the middle of
   * the pressed button (or of a form's .submit). */
  ask(from: Element | null | undefined): void
  /** The answer came. A refusal shocks the cage and zaps the door, and
   * the emptied field (if any) flashes; anything else rests the cage.
   * Calls after the first for one ask do nothing. */
  answered(err?: unknown, emptied?: HTMLElement | null): void
  /** A change of screen inside a form (the second step's stages): the
   * old form goes, the wordmark glides, the new form rises. */
  swap(change: () => void | Promise<void>): Promise<void>
}

const KEY = Symbol('door-motion')
const NONE: DoorMotion = { ask() {}, answered() {}, swap: async (change) => void (await change()) }

export const provideMotion = (m: DoorMotion) => setContext(KEY, m)
export const useMotion = (): DoorMotion => getContext<DoorMotion | undefined>(KEY) ?? NONE

/** The button a submit or click event was for: the submitter, the
 * clicked button, or the form's .submit. */
export function pressed(e: Event): Element | null {
  const s = (e as SubmitEvent).submitter
  if (s) return s
  const t = e.currentTarget
  if (t instanceof HTMLFormElement) return t.querySelector('.submit')
  return t instanceof Element ? t : null
}
