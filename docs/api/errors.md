# API errors

Every failure under `/api/` and `/ingest/` is an
[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem document, sent as
`application/problem+json` with `Cache-Control: no-store` and
`X-Content-Type-Options: nosniff`:

```json
{
  "type": "/docs/api/errors.md#bad-request",
  "title": "Bad Request",
  "status": 400,
  "detail": "limit must be an integer"
}
```

- `type` names the kind of error. It is `/docs/api/errors.md#` followed by
  one of the anchors below: the path of this document in the repository.
  Treat it as a name to compare, not a link: birdcage does not serve it.
- `title` is the HTTP status text. `status` is the HTTP status code.
- `detail` says what went wrong with this request, in plain words. It never
  carries internal error text such as a database message: those go to the
  server log.

Answers from `/ingest/` also carry `error`, equal to `detail`, because agents
older than the next minor release read that member. It will be dropped then;
read `detail`.

Sign-in routes (`/api/auth/*`, `/api/tokens`) are answered by the sign-in
library and keep its own problem types. One route is an exception: unlocking
another account (`POST /api/auth/users/{id}/unlock`) also answers with
`bad-request`, `no-local-password` and `too-large` from this document.

List routes all page the same way: see [paging.md](paging.md).

## bad-request

400. Something in the request is wrong: a query parameter out of range, a
body that is not the JSON the route expects. `detail` names what.

## unauthorized

401. The request has no valid credential: no token, an unknown or expired
one, or a client certificate that does not match it.

## forbidden

403. The credential is valid but may not do this: an API token on an
admin route, an account that is not an admin, or an admin write without the
dashboard's own headers.

## admin-writes-off

403. An admin write (self-test, maintenance, deleting protected alerts,
sending a test phone alert) from a signed-in admin, on a server with no `BIRDCAGE_PUBLIC_URL`. Admin writes
are refused until it is set, because there is no address to check the
request against.

## wrong-address

403. An admin write from a signed-in admin, made from an address other than
`BIRDCAGE_PUBLIC_URL`. The `public_url` member is the address to use.

## not-found

404. Nothing is at this address, or the thing it names (a canary id, say)
does not exist.

## method-not-allowed

405. The address exists but does not take this method. The `Allow` header
lists the methods it does take.

## conflict

409. The request clashes with what is stored: the value changed since it
was read, or it is set on the host and cannot be changed here. Refusing to
delete protected alerts adds `missing`, `not_protected` and `too_young`,
each a `count` and up to 50 `ids`.

## selftest-not-ready

409. A self-test was asked for on a canary that has not been heard from yet,
so there is nothing to test.

## selftest-no-ports

409. A self-test was asked for on a canary with no ports to test.

## no-local-password

409. An admin whose account has no password here, because it signs in
through single sign-on, asked to unlock another account. Set a password on
the admin's own account first.

## too-large

413. The request body is larger than the route accepts.

## too-many-requests

429. This sender has made too many requests. Wait, then try again.

## test-alert-too-soon

429. A test phone alert was sent less than 10 seconds ago, or is still being
sent. Nothing was sent this time. The `Retry-After` header says how many
seconds to wait.

## internal-error

500. Something failed on the server. `detail` is deliberately generic; the
server log has the cause.

## unavailable

503. The server cannot do this right now, for example because the database
is not answering, or the feature is not set up on this server. Trying again
later may work.
