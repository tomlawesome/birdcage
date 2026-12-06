// #276: how the settings sections say a refused request (people and keys share it).
import { detailOf, kindOf, statusOf, TOO_MANY } from '../door/messages'
import { SECOND_FAILED } from '../account/messages'
import { reasonSentence } from '../account/reason'

/** The session is gone: the one 401 that means sign in again. */
export const gone = (err: unknown) => statusOf(err) === 401 && kindOf(err) === 'sign-in-required'

/** The server's own reason, made a sentence; a refusal with none says it did not work. */
export function sentence(err: unknown): string {
  if (statusOf(err) === 429) return TOO_MANY
  const d = detailOf(err)
  return d ? reasonSentence(d) : SECOND_FAILED
}
