package problem

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
)

// #217: which type and detail each status and kind answers with.
func TestBodyKind(t *testing.T) {
	cases := map[string]struct {
		status       int
		anchor       string
		detail       string
		wantType     string
		wantDetail   string
		wantTypeText string
	}{
		"default kind":                 {403, "", "", DocPath + "#forbidden", "this credential cannot use this route", "Forbidden"},
		"named kind":                   {403, "wrong-address", "", DocPath + "#wrong-address", "the request did not come from this server's own address", "Forbidden"},
		"own detail":                   {404, "", "no such canary", DocPath + "#not-found", "no such canary", "Not Found"},
		"blank detail is the default":  {404, "", "  ", DocPath + "#not-found", "there is nothing at this address", "Not Found"},
		"unknown kind":                 {409, "no-such-kind", "", DocPath + "#conflict", "the request conflicts with what is stored", "Conflict"},
		"kind of another status":       {409, "forbidden", "", DocPath + "#conflict", "the request conflicts with what is stored", "Conflict"},
		"test alert too soon":          {429, "test-alert-too-soon", "", DocPath + "#test-alert-too-soon", "wait a few seconds, then try again", "Too Many Requests"},
		"default 429":                  {429, "", "", DocPath + "#too-many-requests", "too many requests: wait, then try again", "Too Many Requests"},
		"status with no documentation": {418, "", "", "about:blank", "i'm a teapot", "I'm a teapot"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := BodyKind(tc.status, tc.anchor, tc.detail, nil)
			want := map[string]any{"type": tc.wantType, "title": tc.wantTypeText, "status": tc.status, "detail": tc.wantDetail}
			if !maps.Equal(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
	if got := Type(http.StatusUnauthorized); got != DocPath+"#unauthorized" {
		t.Errorf("Type(401) = %q", got)
	}
}

// Extension members are added, and can never replace the standard ones.
func TestExtraMembersCannotReplaceTheStandardOnes(t *testing.T) {
	extra := map[string]any{"error": "x", "type": "evil", "title": "evil", "status": 200, "detail": "evil"}
	got := Body(http.StatusBadRequest, "bad name", extra)
	want := map[string]any{"error": "x", "type": DocPath + "#bad-request", "title": "Bad Request", "status": 400, "detail": "bad name"}
	if !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if extra["detail"] != "evil" {
		t.Error("the caller's map was changed")
	}
}

func TestWriteSendsAnUncachedProblem(t *testing.T) {
	for name, tc := range map[string]struct {
		write    func(http.ResponseWriter)
		status   int
		wantType string
	}{
		"Write":     {func(w http.ResponseWriter) { Write(w, 429, "", map[string]any{"error": "slow"}) }, 429, DocPath + "#too-many-requests"},
		"WriteKind": {func(w http.ResponseWriter) { WriteKind(w, 409, "selftest-no-ports", "", nil) }, 409, DocPath + "#selftest-no-ports"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.write(rec)
			if rec.Code != tc.status {
				t.Errorf("status = %d, want %d", rec.Code, tc.status)
			}
			for header, want := range map[string]string{
				"Content-Type":           "application/problem+json",
				"Cache-Control":          "no-store",
				"X-Content-Type-Options": "nosniff",
			} {
				if got := rec.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if body["type"] != tc.wantType || body["status"] != float64(tc.status) {
				t.Errorf("body = %v", body)
			}
		})
	}
}

// RFC 9110 s15.5.6: a 405 names the methods the address does accept, and
// the methods in the table still reach their own handlers.
func TestRegisterMethodNotAllowed(t *testing.T) {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	routes := []Route{{"GET", "/api/x"}, {"DELETE", "/api/x"}, {"POST", "/api/y"}}
	for _, r := range routes {
		mux.HandleFunc(r.Method+" "+r.Path, ok)
	}
	RegisterMethodNotAllowed(mux, routes, func(w http.ResponseWriter, status int, detail string) {
		Write(w, status, detail, nil)
	})

	for _, tc := range []struct {
		method, path string
		status       int
		allow        string
	}{
		{"GET", "/api/x", 204, ""},
		{"HEAD", "/api/x", 204, ""},
		{"DELETE", "/api/x", 204, ""},
		{"PUT", "/api/x", 405, "DELETE, GET, HEAD"},
		{"POST", "/api/y", 204, ""},
		{"GET", "/api/y", 405, "POST"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || rec.Header().Get("Allow") != tc.allow {
			t.Errorf("%s %s = %d, Allow %q; want %d, %q", tc.method, tc.path, rec.Code, rec.Header().Get("Allow"), tc.status, tc.allow)
		}
	}
}
