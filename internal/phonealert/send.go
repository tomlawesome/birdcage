package phonealert

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reason is why a send failed: a fixed code, the same in the log, the API,
// the audit log and the database. The sentences people read are made from it
// elsewhere. It is never the text of an error, which may hold the address.
type Reason string

const (
	ReasonNotSetUp      Reason = "not-set-up"
	ReasonNameNotFound  Reason = "name-not-found"
	ReasonCannotConnect Reason = "cannot-connect"
	ReasonTimedOut      Reason = "timed-out"
	ReasonCertificate   Reason = "certificate-not-trusted"
	ReasonRedirected    Reason = "redirected"
	ReasonCredential    Reason = "token-refused"
	ReasonNotFound      Reason = "not-found"
	ReasonRateLimited   Reason = "rate-limited"
	ReasonServerError   Reason = "server-error"
	ReasonServiceFailed Reason = "service-failed"
	ReasonRefusedStatus Reason = "refused-status"
)

const (
	connectTimeout = 5 * time.Second
	attemptTimeout = 10 * time.Second
	// maxBody is how much of an answer is read, and thrown away.
	maxBody = 4 << 10
	// maxAnswerHeader bounds the answer's header, whose default is 1 MB.
	maxAnswerHeader = 16 << 10
	// maxRetryAfter is the longest wait a server can ask for.
	maxRetryAfter = 60 * time.Second
)

// newTransport builds the transport for both channels: certificates always
// checked, TLS 1.2 or later, no proxy, HTTP/1.1. Alerts are rare, so no
// connection is kept.
func newTransport(roots *x509.CertPool) http.RoundTripper {
	return &http.Transport{
		Proxy:                  nil,
		DialContext:            (&net.Dialer{Timeout: connectTimeout}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		TLSNextProto:           map[string]func(string, *tls.Conn) http.RoundTripper{},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxAnswerHeader,
	}
}

// target is where and how one channel sends.
type target struct {
	// address is the whole request address. For Apprise it holds the key.
	address string
	// authorization is the header's value, "" for none.
	authorization string
	body          func(a Alert, link string) any
	// apprise passes each alert on to several services. Once a request
	// has been sent some may have it, so only a connection that could not
	// be made is tried again.
	apprise bool
}

type ntfyBody struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click,omitempty"`
}

func ntfyTarget(cfg *NtfyConfig) target {
	return target{
		address:       cfg.URL + "/",
		authorization: "Bearer " + cfg.token,
		body: func(a Alert, link string) any {
			level := levels[a.level]
			return ntfyBody{
				Topic: cfg.Topic, Title: a.title, Message: a.text,
				Priority: level.ntfyPriority, Tags: []string{level.ntfyTag}, Click: link,
			}
		},
	}
}

type appriseBody struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Type   string `json:"type"`
	Format string `json:"format"`
	Tag    string `json:"tag,omitempty"`
}

func appriseTarget(cfg *AppriseConfig) target {
	t := target{
		address: cfg.URL + "/notify/" + cfg.key,
		apprise: true,
		body: func(a Alert, link string) any {
			text := a.text
			if link != "" {
				text += "\n" + link
			}
			return appriseBody{Title: a.title, Body: text, Type: levels[a.level].appriseType, Format: "text", Tag: cfg.Tag}
		},
	}
	if cfg.User != "" {
		t.authorization = "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.User+":"+cfg.password))
	}
	return t
}

// outcome is what one attempt came to. reason is "" when the server accepted
// the alert, status 0 when no answer came.
type outcome struct {
	reason Reason
	status int
	// retry says another attempt may do better. after is the wait the
	// server asked for; jitter changes it like any wait, so the next
	// attempt can come a little sooner.
	retry bool
	after time.Duration
}

// attempt makes one request.
//
// It calls the transport itself and not an http.Client, which acts on
// redirects: this way a 3xx is only ever a status, whatever its Location
// header holds, and the token cannot go to a second host.
func (t target) attempt(ctx context.Context, transport http.RoundTripper, a Alert, link string, now func() time.Time) outcome {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()

	payload, err := json.Marshal(t.body(a, link))
	if err != nil {
		return t.failed(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.address, bytes.NewReader(payload))
	if err != nil {
		return t.failed(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if t.authorization != "" {
		req.Header.Set("Authorization", t.authorization)
	}

	resp, err := transport.RoundTrip(req)
	if err != nil {
		return t.failed(err)
	}
	defer func() { _ = resp.Body.Close() }()
	// After a 101 the body is the bare connection, which ctx no longer
	// ends: reading it could last for ever.
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_, _ = io.CopyN(io.Discard, resp.Body, maxBody)
	}
	return t.answered(resp.StatusCode, resp.Header.Get("Retry-After"), now())
}

// failed turns an error of net/http into a fixed reason.
func (t target) failed(err error) outcome {
	var dial *net.OpError
	notSent := errors.As(err, &dial) && dial.Op == "dial"
	o := outcome{reason: ReasonCannotConnect, retry: notSent || !t.apprise}

	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.As(err, &dns):
		o.reason = ReasonNameNotFound
	case errors.As(err, &certificate):
		// It does not heal in the time retries take.
		o.reason, o.retry = ReasonCertificate, false
	case notSent:
	case errors.Is(err, context.DeadlineExceeded):
		o.reason = ReasonTimedOut
	}
	return o
}

// answered turns an answer's status into a fixed reason.
func (t target) answered(status int, retryAfter string, now time.Time) outcome {
	if status == http.StatusOK {
		return outcome{status: status}
	}
	o := outcome{status: status, reason: ReasonRefusedStatus}
	switch {
	case status >= 300 && status < 400:
		o.reason = ReasonRedirected
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		o.reason = ReasonCredential
	case status == http.StatusNotFound:
		o.reason = ReasonNotFound
	case status == http.StatusRequestTimeout:
		o.retry = true
	case status == http.StatusTooManyRequests:
		o.reason, o.retry = ReasonRateLimited, true
	case status >= 500:
		o.reason, o.retry = ReasonServerError, true
	case status == http.StatusFailedDependency && t.apprise:
		o.reason = ReasonServiceFailed
	}
	o.retry = o.retry && !t.apprise
	if o.retry {
		o.after = parseRetryAfter(retryAfter, now)
	}
	return o
}

// parseRetryAfter reads a Retry-After header, a number of seconds or a date,
// as a wait of at most maxRetryAfter. Anything else is no wait.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		// Compared before the multiplication, which could overflow.
		return time.Duration(min(seconds, uint64(maxRetryAfter/time.Second))) * time.Second
	}
	at, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	return min(max(at.Sub(now), 0), maxRetryAfter)
}
