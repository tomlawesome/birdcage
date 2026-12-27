// #276: the sentences the account sheets say beside the door's own
// (src/door/messages.ts, which the sheets reuse for the shared ones).
export const CHANGE_FAILED = 'Could not change the password. Try again.'
export const CURRENT_NOT_RIGHT = 'The current password is not right.'
export const NO_PASSWORD_HERE = 'This account signs in through your identity provider and has no password here.'

// #276 slice 2 (round 28, scenes 3 to 6): the second-step sheets.
export const AUTH_OFF_LEAD = 'Sign-in will still ask for a passkey.'
export const AUTH_OFF_LAST_LEAD =
  "This removes the second step at sign-in. It is the only one this account has: turning it off signs you out now, and you'll set one up again the next time you sign in."
export const CODES_NEW_LEAD = 'Your old codes stop working.'
export const TOTP_LEAD = 'Scan this with your authenticator app, or type the secret in by hand.'
export const TOTP_NOTE = "When the setup is finished, this account is signed out everywhere else. You'll stay signed in here."
export const CODES_LEAD =
  'Ten recovery codes. Each works once, in place of a code or a passkey, if you lose them. Save them somewhere safe now: this is the only time they are shown.'
export const REMOVE_LAST_LEAD = 'This is your only second step. Removing it signs you out, and you add a new one at your next sign-in.'
export const NO_PASSKEYS = 'No passkeys.'
export const SECOND_FAILED = 'That did not work. Try again.'
export const PASSKEY_NOT_MADE = 'No passkey was made. Try again.'
export const PASSKEY_KEEPS_ADMIN_IN = 'This is the only passkey that can sign an admin in. Add another first.'
export const PASSKEYS_NOT_LOADED = 'Could not load the passkeys. Try again.'
export const CONFLICT = 'That cannot be done right now. Check what is already set up.'
export const PASSKEY_DROPPED = 'The passkey was dropped: its codes were not saved in time. Add it again.'
export const STARTING = 'Starting…'

// #276 slice 3: the settings page's people (round 26 and 28's words; these few are the page's own).
export const ADMIN_NOTE = 'Admins can change settings, people and keys.'
export const LETIN_NOTE = 'You get a one-time code to give them.'
export const SETTINGS_REFUSED = 'Settings is for admins only.'
export const ENTER_NAME = 'Enter a name.'

// #276 slice 4: the settings page's keys. Decided without a drawing: the new-key form's words, the
// shown-once sentence, the empty list.
export const KEYS_NOT_LOADED = 'Could not load the keys. Try again.'
export const PHONE_ALERTS_NOT_LOADED = 'Could not load the phone alerts. Try again.'
export const NO_KEYS = 'No keys yet.'
export const KEY_ONCE = 'This is the only time the key is shown.'
export const KEY_REVOKE_NOTE = 'Anything using this key loses access. This cannot be undone.'
