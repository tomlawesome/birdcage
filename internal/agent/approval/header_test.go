package approval

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// A message whose header is malformed is refused before anything parses
// it. RFC 5322 section 2.2 says what a header line is, and section 3.6.8
// what a field name is: one or more printable US-ASCII characters (33 to
// 126) other than the colon, with the colon straight after.

// maxMalformedReason is the longest refusal these tests allow for a
// malformed header: room for a sentence and a short quoted name.
const maxMalformedReason = 256

// headerFixture is one signed message that Verify accepts, for a test to
// spoil one line of.
type headerFixture struct {
	now time.Time
	key testKey
	raw []byte
}

func newHeaderFixture(t *testing.T) headerFixture {
	t.Helper()
	now := fixedNow(t)
	key := rsaTestKey(t)
	f := headerFixture{now: now, key: key, raw: sign(t, baseMessage(now), key, testDomain, testSelector, nil)}
	f.accept(t, f.raw)
	return f
}

func (f headerFixture) accept(t *testing.T, raw []byte) Approval {
	t.Helper()
	got, err := Verify(context.Background(), raw, rules(f.now, f.key))
	if err != nil {
		t.Fatalf("Verify refused a message with a well-formed header: %v", err)
	}
	return got
}

// refuse requires raw to be refused for its malformed header, by a check
// that runs before the message is parsed, with a reason fit to store and
// print.
func (f headerFixture) refuse(t *testing.T, raw []byte) {
	t.Helper()
	r := rules(f.now, f.key)
	r.Seen = func(string) bool {
		t.Error("the replay check was reached for a message with a malformed header")
		return false
	}
	resolve := r.Resolver
	r.Resolver = func(name string) ([]string, error) {
		t.Error("a key was looked up for a message with a malformed header")
		return resolve(name)
	}

	_, err := Verify(context.Background(), raw, r)
	if err == nil {
		t.Fatal("Verify accepted a message with a malformed header")
	}
	reason := err.Error()
	if !strings.HasPrefix(reason, "approval: ") || !strings.Contains(reason, "malformed header") {
		t.Errorf("reason = %q, want it to start %q and mention a malformed header", reason, "approval: ")
	}
	// The parser's own refusal can also mention a malformed header line.
	if strings.Contains(reason, "could not be parsed as an email") {
		t.Errorf("reason = %q, want the header check's own refusal, not the parser's", reason)
	}
	if len(reason) > maxMalformedReason {
		t.Errorf("the reason is %d bytes long, want at most %d", len(reason), maxMalformedReason)
	}
	if strings.ContainsFunc(reason, func(c rune) bool { return c < ' ' || c == 0x7f }) {
		t.Errorf("reason = %q, want control characters quoted", reason)
	}
}

// headerField returns the start and end of the field called name in raw,
// with its folded lines and its last line ending.
func headerField(t *testing.T, raw []byte, name string) (start, end int) {
	t.Helper()
	for start < len(raw) {
		end = start
		for {
			n := bytes.Index(raw[end:], []byte("\r\n"))
			if n < 0 {
				t.Fatalf("test setup: no %s field", name)
			}
			end += n + 2
			if end >= len(raw) || (raw[end] != ' ' && raw[end] != '\t') {
				break
			}
		}
		if bytes.HasPrefix(raw[start:end], []byte(name+":")) {
			return start, end
		}
		start = end
	}
	t.Fatalf("test setup: no %s field", name)
	return 0, 0
}

// rename gives the field called name another name, leaving its value and
// place alone.
func rename(t *testing.T, raw []byte, name, to string) []byte {
	t.Helper()
	start, _ := headerField(t, raw, name)
	return bytes.Join([][]byte{raw[:start], []byte(to), raw[start+len(name):]}, nil)
}

// appendHeader puts line last in the header.
func appendHeader(t *testing.T, raw []byte, line string) []byte {
	t.Helper()
	head, body, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		t.Fatal("test setup: the message has no empty line")
	}
	return bytes.Join([][]byte{head, []byte("\r\n" + line + "\r\n\r\n"), body}, nil)
}

var protectedNames = []string{"From", "Subject", "Date", "Message-ID", "DKIM-Signature"}

// Catches a protected field with a malformed name being let through,
// whatever other fields the message has.
func TestVerifyRefusesAMalformedProtectedFieldName(t *testing.T) {
	f := newHeaderFixture(t)
	malformed := []struct {
		what string
		name func(string) string
	}{
		{"space", func(n string) string { return n + " " }},
		{"tab", func(n string) string { return n + "\t" }},
		{"vertical tab", func(n string) string { return n + "\v" }},
		{"no-break space", func(n string) string { return n + "\u00a0" }},
		{"non-ASCII letter", func(n string) string { return n + "\u00e9" }},
		{"control byte", func(n string) string { return n + "\x01" }},
		{"delete byte", func(n string) string { return n + "\x7f" }},
		{"space inside", func(n string) string { return n[:2] + " " + n[2:] }},
		{"empty", func(string) string { return "" }},
	}
	for _, name := range protectedNames {
		start, end := headerField(t, f.raw, name)
		wellFormed := f.raw[start:end]
		for _, m := range malformed {
			t.Run(name+"/"+m.what, func(t *testing.T) {
				spoiled := rename(t, f.raw, name, m.name(name))
				f.refuse(t, append(bytes.Clone(wellFormed), spoiled...))
			})
		}
	}
}

// Catches a check that looks only at the fields this package reads, or
// only at part of the header. Each case is a pair: the first line is
// well formed and accepted in the same place.
func TestVerifyRefusesAMalformedHeaderLine(t *testing.T) {
	f := newHeaderFixture(t)
	cases := []struct{ what, good, bad string }{
		{"space before the colon", "X-Note: a", "X-Note : a"},
		{"empty name", "X-Note: a", ": a"},
		{"no colon", "X-Note: a", "X-Note a"},
		{"bare CR in a value", "X-Note: ab", "X-Note: a\rb"},
		{"bare CR in a name", "X-Note: a", "X-No\rte: a"},
		{"bare CR before the line ending", "X-Note: a", "X-Note: a\r"},
		{"bare CR in a folded line", "X-Note: a\r\n bc", "X-Note: a\r\n b\rc"},
		{"NUL in a value", "X-Note: ab", "X-Note: a\x00b"},
		{"NUL in a name", "X-Note: a", "X-No\x00te: a"},
		{"NUL in a folded line", "X-Note: a\r\n bc", "X-Note: a\r\n b\x00c"},
	}
	for _, c := range cases {
		t.Run(c.what+"/first", func(t *testing.T) {
			f.accept(t, prepend(f.raw, c.good))
			f.refuse(t, prepend(f.raw, c.bad))
		})
		t.Run(c.what+"/last", func(t *testing.T) {
			f.accept(t, appendHeader(t, f.raw, c.good))
			f.refuse(t, appendHeader(t, f.raw, c.bad))
		})
	}
}

// Catches a colon on a folded line being taken for the one that ends the
// name, which stands on the field's own first line.
func TestVerifyRefusesANameWithItsColonOnAFoldedLine(t *testing.T) {
	f := newHeaderFixture(t)
	for what, fold := range map[string]string{"space": "\r\n ", "tab": "\r\n\t"} {
		t.Run(what, func(t *testing.T) {
			f.accept(t, prepend(f.raw, "X-Note:"+fold+": a"))
			f.refuse(t, prepend(f.raw, "X-Note"+fold+": a"))
			f.refuse(t, prepend(f.raw, "X-Note"+fold+"b: a"))
			f.refuse(t, appendHeader(t, f.raw, "X-Note"+fold+": a"))
			for _, name := range protectedNames {
				start, end := headerField(t, f.raw, name)
				f.refuse(t, append(bytes.Clone(f.raw[start:end]), rename(t, f.raw, name, name+fold)...))
			}
		})
	}
}

// Catches a line of white space being taken for the empty line that ends
// the header: the lines after it are still header lines.
func TestVerifyChecksTheHeaderPastALineOfWhiteSpace(t *testing.T) {
	f := newHeaderFixture(t)
	for what, blank := range map[string]string{"space": " ", "tab": "\t", "spaces and tabs": " \t \t"} {
		t.Run(what, func(t *testing.T) {
			before := "X-Note: a\r\n" + blank + "\r\n"
			f.accept(t, prepend(f.raw, before+"X-Other: b"))
			f.refuse(t, prepend(f.raw, before+"X-Other : b"))
			f.refuse(t, prepend(f.raw, before+"X-Other b"))
			f.refuse(t, prepend(f.raw, before+"X-Other: b\x00"))

			// White space in place of the empty line does not end the header.
			f.refuse(t, bytes.Replace(f.raw, []byte("\r\n\r\n"), []byte("\r\n"+blank+"\r\n"), 1))
		})
	}
}

// Catches a name rule that works on letters rather than bytes: U+017F and
// U+212A have an ASCII letter as their other case.
func TestVerifyRefusesANameWithANonASCIICaseVariant(t *testing.T) {
	f := newHeaderFixture(t)
	for _, c := range []struct{ name, variant string }{
		{"Subject", "\u017fubject"},
		{"Message-ID", "Me\u017f\u017fage-ID"},
		{"DKIM-Signature", "DKIM-\u017fignature"},
		{"DKIM-Signature", "D\u212aIM-Signature"},
	} {
		t.Run(c.variant, func(t *testing.T) {
			spoiled := rename(t, f.raw, c.name, c.variant)
			f.refuse(t, spoiled)
			start, end := headerField(t, f.raw, c.name)
			f.refuse(t, append(bytes.Clone(f.raw[start:end]), spoiled...))
			f.refuse(t, appendHeader(t, f.raw, c.variant+": a"))
		})
	}
}

// Catches a DKIM-Signature field with a malformed name being passed over
// because the message has a good signature.
func TestVerifyRefusesAMalformedSignatureFieldNameBesideAGoodOne(t *testing.T) {
	f := newHeaderFixture(t)
	const other = ": v=1; a=rsa-sha256; d=example.org; s=other; h=From; bh=YQ==; b=YQ=="
	f.accept(t, prepend(f.raw, "DKIM-Signature"+other))
	for _, name := range []string{
		"DKIM-Signature ", "DKIM-Signature\t", "DKIM-Signature\v", "DKIM-Signature\u00a0",
		"DKIM-\u017fignature", "D\u212aIM-Signature",
	} {
		for what, value := range map[string]string{"another domain": other, "not a signature": ": a", "no value": ":"} {
			t.Run(name+"/"+what, func(t *testing.T) {
				f.refuse(t, prepend(f.raw, name+value))
				f.refuse(t, appendHeader(t, f.raw, name+value))
			})
		}
	}
}

// Catches a continuation being allowed with no field above it to continue.
func TestVerifyRefusesAHeaderStartingWithAContinuation(t *testing.T) {
	f := newHeaderFixture(t)
	for what, line := range map[string]string{
		"space":            " a",
		"tab":              "\ta",
		"space and a name": " X-Note: a",
		"space alone":      " ",
	} {
		t.Run(what, func(t *testing.T) {
			f.refuse(t, prepend(f.raw, line))
		})
	}
}

// Catches a header section being read to the end of the message when no
// empty line closes it.
func TestVerifyRefusesAHeaderWithNoEmptyLine(t *testing.T) {
	f := newHeaderFixture(t)
	head, _, ok := bytes.Cut(f.raw, []byte("\r\n\r\n"))
	if !ok {
		t.Fatal("test setup: the message has no empty line")
	}
	t.Run("last line ended", func(t *testing.T) {
		f.refuse(t, append(bytes.Clone(head), "\r\n"...))
	})
	t.Run("last line not ended", func(t *testing.T) {
		f.refuse(t, bytes.Clone(head))
	})
}

// Catches a check that runs before the line endings are normalised and so
// misses a message with bare line feeds.
func TestVerifyRefusesAMalformedHeaderWithBareLineFeeds(t *testing.T) {
	f := newHeaderFixture(t)
	flatten := func(raw []byte) []byte { return bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")) }
	f.accept(t, flatten(prepend(f.raw, "X-Note: a")))
	f.refuse(t, flatten(prepend(f.raw, "X-Note : a")))
	f.refuse(t, flatten(appendHeader(t, f.raw, "X-Note : a")))
}

// Catches the refusal repeating a name of any length; refuse limits how
// long the whole reason may be.
func TestVerifyDoesNotEchoALongMalformedName(t *testing.T) {
	f := newHeaderFixture(t)
	long := strings.Repeat("N", 5000)
	for what, line := range map[string]string{
		"space before the colon": long + " : a",
		"no colon":               long,
	} {
		t.Run(what, func(t *testing.T) {
			f.refuse(t, prepend(f.raw, line))
		})
	}
}

// --- still accepted ---

// Catches a check that knows field names in one case only.
func TestVerifyAcceptsFieldNamesInAnyCase(t *testing.T) {
	f := newHeaderFixture(t)
	for what, recase := range map[string]func(string) string{
		"upper": strings.ToUpper,
		"lower": strings.ToLower,
		"mixed": func(n string) string { return strings.ToLower(n[:1]) + strings.ToUpper(n[1:]) },
	} {
		t.Run(what, func(t *testing.T) {
			raw := f.raw
			for _, name := range protectedNames {
				raw = rename(t, raw, name, recase(name))
			}
			f.accept(t, raw)
		})
	}
}

// Catches a rule for names being applied to values or to folded lines.
func TestVerifyAcceptsWellFormedValues(t *testing.T) {
	f := newHeaderFixture(t)
	token := Token(testReference)
	for what, subject := range map[string]string{
		"folded with a space":     "Re: " + token + "\r\n upgrade",
		"folded with a tab":       "Re: " + token + "\r\n\tupgrade",
		"folded at the start":     "\r\n Re: " + token,
		"folded line has a colon": "Re: " + token + "\r\n upgrade : now",
		"UTF-8":                   "Re: " + token + " grüße",
		"8-bit, not UTF-8":        "Re: " + token + " gr\xfc\xdfe",
	} {
		t.Run(what, func(t *testing.T) {
			raw := sign(t, baseMessage(f.now).set("Subject", subject), f.key, testDomain, testSelector, nil)
			if got := f.accept(t, raw); !strings.Contains(got.Subject, token) {
				t.Errorf("Subject = %q, want it to contain %q", got.Subject, token)
			}
			flattened := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			f.accept(t, flattened)
		})
	}
}

// Catches a list of known fields, or a narrower set of characters than
// the RFC allows in a name.
func TestVerifyAcceptsUnknownFields(t *testing.T) {
	f := newHeaderFixture(t)
	for _, line := range []string{
		"X-Unknown: a",
		"X-Unknown:a",
		"X-Unknown:",
		"X-1234-Id5: a",
		"9lives: a",
		"X.Dotted.Name: a",
		"X_Under_Score: a",
		"!: a",
		"~: a",
	} {
		t.Run(line, func(t *testing.T) {
			f.accept(t, prepend(f.raw, line))
			f.accept(t, appendHeader(t, f.raw, line))
		})
	}
}

// Catches the header rules being applied past the empty line.
func TestVerifyAppliesTheHeaderRulesToTheHeaderOnly(t *testing.T) {
	f := newHeaderFixture(t)
	m := baseMessage(f.now)
	m.body = " Yes\r\nX-Note : a\r\n: a\r\nno colon\r\na\x00b\r\n\r\nX-Note\t: a\r\n"
	f.accept(t, sign(t, m, f.key, testDomain, testSelector, nil))
}

// --- one reading of names and domains ---

// Catches the count checks telling fields apart by the case of their names.
func TestVerifyCountsFieldsWhateverTheCaseOfTheirNames(t *testing.T) {
	f := newHeaderFixture(t)
	for name, want := range map[string]string{
		"From":           "2 From headers",
		"Subject":        "2 Subject headers",
		"Date":           "2 Date headers",
		"Message-ID":     "2 Message-ID headers",
		"DKIM-Signature": "carries 2 DKIM signatures from " + testDomain,
	} {
		t.Run(name, func(t *testing.T) {
			upper := rename(t, f.raw, name, strings.ToUpper(name))
			f.accept(t, upper)
			lower := rename(t, f.raw, name, strings.ToLower(name))
			f.accept(t, lower)
			start, end := headerField(t, lower, strings.ToLower(name))
			mustReject(t, append(bytes.Clone(lower[start:end]), upper...), rules(f.now, f.key), want)
		})
	}
}

// Catches domains being compared by more than ASCII case: U+017F and
// U+212A have an ASCII letter as their other case, but a domain holding
// one is another domain.
func TestVerifyComparesDomainsByASCIICaseOnly(t *testing.T) {
	const pinned = "kiosk.example"
	now := fixedNow(t)
	key := rsaTestKey(t)
	from := func(domain string) message {
		return baseMessage(now).set("From", "admin@"+domain)
	}
	// published is a Rules pinned to the domain above, with the key
	// published for each of domains.
	published := func(domains ...string) Rules {
		r := rules(now, key)
		r.PinnedFrom = "admin@" + pinned
		records := map[string]string{}
		for _, d := range domains {
			records[testSelector+"._domainkey."+d] = key.txt
		}
		r.Resolver = resolverFor(records)
		return r
	}

	t.Run("ASCII case", func(t *testing.T) {
		const variant = "KIOSK.Example"
		raw := sign(t, from(variant), key, variant, testSelector, nil)
		if _, err := Verify(context.Background(), raw, published(variant)); err != nil {
			t.Fatalf("Verify refused the pinned domain in another case: %v", err)
		}
	})

	for _, other := range []string{"\u212aiosk.example", "kio\u017fk.example"} {
		t.Run(other+"/signature", func(t *testing.T) {
			raw := sign(t, from(pinned), key, other, testSelector, nil)
			r := published(other)
			mustReject(t, raw, r, "no DKIM signature was made by "+pinned)
			r.PinnedSigningDomain = pinned
			mustReject(t, raw, r, "no DKIM signature was made by "+pinned)
			// The signature itself is good, for the domain that made it.
			r.PinnedSigningDomain = other
			if _, err := Verify(context.Background(), raw, r); err != nil {
				t.Errorf("Verify refused the signature for its own domain: %v", err)
			}
		})
		t.Run(other+"/From", func(t *testing.T) {
			raw := sign(t, from(other), key, pinned, testSelector, nil)
			mustReject(t, raw, published(pinned), "approvals are only accepted from admin@"+pinned)
		})
		// The pinned domain's own signature is the one that has to be good.
		t.Run(other+"/beside a signature that is not valid", func(t *testing.T) {
			raw := sign(t, from(pinned), key, pinned, testSelector, nil)
			good := sign(t, from(pinned), key, other, testSelector, nil)
			start, end := headerField(t, good, "DKIM-Signature")
			both := append(bytes.Clone(good[start:end]), raw...)
			mustReject(t, both, published(other), "the DKIM signature from "+pinned+" is not valid")
		})
	}
}
