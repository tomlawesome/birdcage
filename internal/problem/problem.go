// Package problem writes RFC 9457 problem details (#217): the one error
// shape for every failure under /api/ and /ingest/.
//
// A problem's type is a URI reference of the form
// "/docs/api/errors.md#<anchor>": the path of the repository document that
// explains it, with one anchor per kind of error. It is an identifier, not
// a link birdcage serves; a client compares it as a string. The same kind
// of error (the same status) always carries the same type, whichever route
// answered.
package problem

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
)

// DocPath is the document every problem type points into.
const DocPath = "/docs/api/errors.md"

// kind is one documented problem type: its anchor in DocPath and the detail
// a caller that gives none gets.
type kind struct {
	anchor string
	detail string
}

// kinds is every status birdcage answers with a problem. Each anchor has a
// section in docs/api/errors.md; TestEveryProblemTypeIsDocumented checks.
var kinds = map[int]kind{
	http.StatusBadRequest:            {"bad-request", "the request is not valid"},
	http.StatusUnauthorized:          {"unauthorized", "this request needs a valid credential"},
	http.StatusForbidden:             {"forbidden", "this credential cannot use this route"},
	http.StatusNotFound:              {"not-found", "there is nothing at this address"},
	http.StatusMethodNotAllowed:      {"method-not-allowed", "this address does not accept that method"},
	http.StatusConflict:              {"conflict", "the request conflicts with what is stored"},
	http.StatusRequestEntityTooLarge: {"too-large", "the request body is too large"},
	http.StatusTooManyRequests:       {"too-many-requests", "too many requests: wait, then try again"},
	http.StatusInternalServerError:   {"internal-error", "something went wrong on the server; the server log has the details"},
	http.StatusServiceUnavailable:    {"unavailable", "this is not available right now: try again later"},
}

// Type is the problem type for status: DocPath and the status's anchor, or
// "about:blank" for a status no section documents.
func Type(status int) string {
	if k, ok := kinds[status]; ok {
		return DocPath + "#" + k.anchor
	}
	return "about:blank"
}

// Anchors lists every documented anchor, sorted, for the docs test.
func Anchors() []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k.anchor)
	}
	sort.Strings(out)
	return out
}

// Body is the problem document for status: type, title (the status text),
// status and detail, plus any extension members in extra. An empty detail
// becomes the status's plain default. detail reaches the client, so a
// caller never puts internal error text in it: a 500 logs the cause
// server-side and passes "" or a fixed phrase.
func Body(status int, detail string, extra map[string]any) map[string]any {
	if strings.TrimSpace(detail) == "" {
		detail = kinds[status].detail
		if detail == "" {
			detail = strings.ToLower(http.StatusText(status))
		}
	}
	body := make(map[string]any, len(extra)+4)
	for k, v := range extra {
		body[k] = v
	}
	body["type"] = Type(status)
	body["title"] = http.StatusText(status)
	body["status"] = status
	body["detail"] = detail
	return body
}

// Write sends Body(status, detail, extra) as application/problem+json,
// uncached and not sniffed.
func Write(w http.ResponseWriter, status int, detail string, extra map[string]any) {
	WriteBody(w, status, Body(status, detail, extra))
}

// WriteBody sends an already built problem document. For a caller whose
// extension members depend on the final detail (ingest's legacy "error").
func WriteBody(w http.ResponseWriter, status int, body map[string]any) {
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write problem: %v", err)
	}
}

// Route is one method and path pattern on a ServeMux, for MethodNotAllowed.
type Route struct {
	Method string
	Path   string
}

// RegisterMethodNotAllowed adds, for each path in routes, a method-less
// handler that answers every method the table does not list with a 405
// problem and an Allow header (RFC 9110 s15.5.6). Being method-less it is
// less specific than the "METHOD /path" patterns already on mux, so it only
// catches the others. A GET route also allows HEAD, as ServeMux does.
func RegisterMethodNotAllowed(mux *http.ServeMux, routes []Route, write func(http.ResponseWriter, int, string)) {
	allowed := map[string][]string{}
	order := []string{}
	for _, r := range routes {
		if _, seen := allowed[r.Path]; !seen {
			order = append(order, r.Path)
		}
		allowed[r.Path] = append(allowed[r.Path], r.Method)
		if r.Method == http.MethodGet {
			allowed[r.Path] = append(allowed[r.Path], http.MethodHead)
		}
	}
	for _, path := range order {
		methods := allowed[path]
		sort.Strings(methods)
		allow := strings.Join(methods, ", ")
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", allow)
			write(w, http.StatusMethodNotAllowed, "")
		})
	}
}
