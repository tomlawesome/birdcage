package approval

import (
	"bytes"
	"errors"
	"fmt"
)

// maxQuotedName is how many bytes of a bad field name an error repeats.
const maxQuotedName = 32

// checkHeader refuses a message whose header section is not written as
// RFC 5322 sections 2.2 and 3.6.8 say: every line is either a field, its
// name being one or more printable US-ASCII characters with the colon
// straight after, or the continuation of a field, starting with a space
// or a tab. The section ends at the first line of zero length, so a line
// of only spaces or tabs is a continuation. The rule is on bytes, and on
// names: a field's value may hold any byte but NUL and a CR that is not
// part of a line ending.
//
// raw must have been through normalizeLineEndings.
func checkHeader(raw []byte) error {
	for first := true; ; first = false {
		line, rest, ok := bytes.Cut(raw, []byte("\r\n"))
		if !ok {
			return errors.New("approval: the message has a malformed header: no empty line ends it")
		}
		if len(line) == 0 {
			return nil
		}
		raw = rest

		if bytes.ContainsAny(line, "\r\x00") {
			return errors.New("approval: the message has a malformed header: it holds a NUL or a stray carriage return")
		}
		if line[0] == ' ' || line[0] == '\t' {
			if first {
				return errors.New("approval: the message has a malformed header: it starts with a continuation line")
			}
			continue
		}
		name, _, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			return fmt.Errorf("approval: the message has a malformed header: the line starting %q has no colon", shorten(name))
		}
		if !validFieldName(name) {
			return fmt.Errorf("approval: the message has a malformed header: %q is not a valid field name", shorten(name))
		}
	}
}

// validFieldName is RFC 5322 section 3.6.8's field-name. The caller has
// already cut name at the first colon.
func validFieldName(name []byte) bool {
	for _, c := range name {
		if c < 33 || c > 126 {
			return false
		}
	}
	return len(name) > 0
}

func shorten(name []byte) []byte {
	return name[:min(len(name), maxQuotedName)]
}

// sameDomain compares two domain names whatever the case of their ASCII
// letters. Every other byte must match exactly.
func sameDomain(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lowerASCII(a[i]) != lowerASCII(b[i]) {
			return false
		}
	}
	return true
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}
