package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Paging (issues #220/#221, docs/api/paging.md): every list route pages
// the same way -- cursor-based pagination (AIP-158). The caller sends
// ?limit= (optional; per-route default and maximum, a larger value is
// clamped, a non-positive or non-numeric one is a 400) and ?cursor=
// (optional; the next_cursor of the previous page, verbatim). Each page
// answers "next_cursor": a string to pass back, or null on the last page.
// Rows come newest first with an id-like tiebreak, so rows sharing a
// timestamp page without a gap or a repeat.

// pageCursorVersion is the cursor format. A cursor of any other version
// is refused, so the format can change without old cursors being
// misread.
const pageCursorVersion = 1

// pageCursor is the cursor's content: which route issued it and the sort
// key of the last row shown. It travels as base64url(JSON) and is opaque
// to the caller -- nothing outside this file may depend on its fields.
type pageCursor struct {
	V int    `json:"v"`
	R string `json:"r"`           // the route that issued it
	T string `json:"t,omitempty"` // time sort key, RFC3339Nano
	K string `json:"k,omitempty"` // string tiebreak (visitors' source_ip, a run's digest)
	I int64  `json:"i,omitempty"` // numeric id, the sort key or its tiebreak
}

// Route names carried in cursors. A cursor is valid only on the route
// that issued it.
const (
	pageRouteAlerts   = "alerts"
	pageRouteVisitors = "visitors"
	pageRouteFindings = "findings"
	pageRouteScans    = "scans"
	pageRouteRuns     = "runs"
)

// pageLimits is one route's ?limit= default and maximum.
type pageLimits struct{ def, max int }

var (
	alertsPageLimits   = pageLimits{100, 1000}
	visitorsPageLimits = pageLimits{100, 1000}
	findingsPageLimits = pageLimits{1000, 5000}
	scansPageLimits    = pageLimits{1000, 5000}
	runsPageLimits     = pageLimits{50, 500}
)

// errBadCursor is every cursor fault: the caller is told only that the
// cursor is not one this route issued, not which check failed.
var errBadCursor = errors.New("cursor is not a cursor from this route; pass next_cursor back unchanged, or leave cursor out for the first page")

// encodeCursor returns c, stamped with this version, as the opaque string
// handed out as next_cursor.
func encodeCursor(c pageCursor) string {
	c.V = pageCursorVersion
	b, err := json.Marshal(c)
	if err != nil {
		// A struct of strings and ints cannot fail to marshal.
		panic(fmt.Sprintf("api: encode cursor: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeCursor parses s as a cursor issued by route. Any fault --
// not base64url, not the JSON shape, another version or another route --
// is errBadCursor.
func decodeCursor(s, route string) (pageCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return pageCursor{}, errBadCursor
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var c pageCursor
	if err := dec.Decode(&c); err != nil || dec.More() {
		return pageCursor{}, errBadCursor
	}
	if c.V != pageCursorVersion || c.R != route {
		return pageCursor{}, errBadCursor
	}
	return c, nil
}

// cursorTime parses the cursor's time key, which every time-keyed route
// requires.
func (c pageCursor) cursorTime() (time.Time, error) {
	if c.T == "" {
		return time.Time{}, errBadCursor
	}
	t, err := time.Parse(time.RFC3339Nano, c.T)
	if err != nil {
		return time.Time{}, errBadCursor
	}
	return t, nil
}

// readPage reads ?limit= and ?cursor= for route. ok is false when a
// problem has already been written. cursor is nil when none was sent.
func readPage(w http.ResponseWriter, q url.Values, route string, limits pageLimits) (limit int, cursor *pageCursor, ok bool) {
	limit = limits.def
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			WriteProblem(w, http.StatusBadRequest, "limit must be a positive integer")
			return 0, nil, false
		}
		limit = min(n, limits.max)
	}
	if v := q.Get("cursor"); v != "" {
		c, err := decodeCursor(v, route)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, err.Error())
			return 0, nil, false
		}
		cursor = &c
	}
	return limit, cursor, true
}

// nextCursor is a page's next_cursor: nil (JSON null) unless more rows
// exist, else the encoded cursor build makes from the last row shown.
func nextCursor(more bool, build func() pageCursor) *string {
	if !more {
		return nil
	}
	s := encodeCursor(build())
	return &s
}

// oldNameWarned records which old query names have been logged, so each
// is logged once per process rather than once per request.
var oldNameWarned sync.Map

// canaryFilter reads a canary filter named "canary" (issue #221), also
// accepting the route's old name for one release.
// TODO(next minor release): stop accepting the old name.
// The old name is logged once per process. Both names with different
// values is a 400; ok is false when that problem has been written.
func canaryFilter(w http.ResponseWriter, q url.Values, route, oldName string) (value string, ok bool) {
	value = q.Get("canary")
	if old := q.Get(oldName); old != "" {
		if _, seen := oldNameWarned.LoadOrStore(route+"?"+oldName, true); !seen {
			log.Printf("api: %s?%s= is deprecated and goes in the next minor release; use ?canary=", route, oldName)
		}
		if value != "" && value != old {
			WriteProblem(w, http.StatusBadRequest, fmt.Sprintf("canary and %s name different canaries; use canary alone", oldName))
			return "", false
		}
		value = old
	}
	return value, true
}

// parseTimeFilter parses an RFC3339 time filter, fractional seconds
// (RFC3339Nano) included.
func parseTimeFilter(v string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, v)
}
