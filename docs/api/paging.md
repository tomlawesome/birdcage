# API paging

Every dashboard route that returns a list pages the same way (issues #220,
#221). The routes are:

| Route                         | List field | Default `limit` | Largest `limit` |
| ----------------------------- | ---------- | --------------- | --------------- |
| `GET /api/alerts`             | `alerts`   | 100             | 1000            |
| `GET /api/visitors`           | `visitors` | 100             | 1000            |
| `GET /api/findings`           | `findings` | 1000            | 5000            |
| `GET /api/scans`              | `scans`    | 1000            | 5000            |
| `GET /api/canaries/{id}/runs` | `runs`     | 50              | 500             |

## Asking for a page

- `limit` is how many rows you want. Leave it out for the route's default.
  A number above the largest is treated as the largest. Zero, a negative
  number or anything that is not a whole number is refused with a
  [`bad-request`](errors.md#bad-request) problem.
- `cursor` says where the page starts. Leave it out for the first page. For
  every later page, send the `next_cursor` of the page before, exactly as
  you got it.

Every answer carries `next_cursor`: a string when there is more to read, or
`null` on the last page. Keep asking until it is `null`.

```text
GET /api/alerts?limit=50
  -> { "alerts": [...50 rows...], "next_cursor": "eyJ2IjoxLC..." }
GET /api/alerts?limit=50&cursor=eyJ2IjoxLC...
  -> { "alerts": [...12 rows...], "next_cursor": null }
```

Keep your other query parameters (`range`, `canary`, `state` and so on) the
same from page to page: the cursor marks a place in the list, and a
different filter is a different list.

## Order

Rows come newest first. When rows share a time, they are ordered by their
id (for visitors, their address; for scan runs, a fixed key derived from
the run), so paging through rows that arrived at the same moment never
skips a row or shows one twice.

## The cursor

Treat the cursor as an opaque token: do not read it, build it or change it.
Its content may change between releases. A malformed cursor, or one issued
by a different route, is refused with a `bad-request` problem. The cursor
is not signed: it only marks a place within data the caller can already
read, so an edited cursor can at most start a page somewhere else.

## Times in filters

Time filters such as `since` and `until` on `/api/alerts` take RFC 3339
timestamps, with or without fractional seconds: `2026-01-02T15:04:05Z` and
`2026-01-02T15:04:05.123456789Z` both work.

## Names for a canary

A canary is named by its id. One canary's page is `GET /api/canaries/{id}`,
and list routes that can be narrowed to one canary take `canary=<id>`.

## Old names, kept for one release

These still work in this release and go in the next minor release:

- `GET /api/canary?id=<id>`: use `GET /api/canaries/<id>`. The answer is the
  same.
- `before=` on `/api/alerts` and `/api/visitors`, and the `next_before`
  field they answer with: use `cursor` and `next_cursor`.
- `truncated` on `/api/findings` and `/api/scans`: it is `true` exactly
  when `next_cursor` is not `null`.
- `instance=` on `/api/alerts` and `agent_id=` on `/api/findings`: use
  `canary=`. The server logs a warning the first time an old name is used.
