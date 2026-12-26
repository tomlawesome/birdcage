package scan

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUTF8Cut(t *testing.T) {
	limit := maxReasonLen
	chars := []string{"é", "€", "😀"}
	type tc struct {
		name string
		in   string
	}
	var cases []tc
	cases = append(cases,
		tc{"ascii_over", strings.Repeat("a", limit+50)},
		tc{"at_limit", strings.Repeat("a", limit)},
		tc{"under_limit", "short é €"},
		tc{"multibyte_exactly_at_limit", strings.Repeat("a", limit-2) + "é"},
	)
	for _, c := range chars {
		w := len(c)
		// off bytes before the limit the character starts; off < w straddles.
		for off := 1; off <= 3; off++ {
			in := strings.Repeat("a", limit-off) + strings.Repeat(c, 5)
			cases = append(cases, tc{c + "_start_" + strconv.Itoa(off) + "_before_limit_w" + strconv.Itoa(w), in})
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !utf8.ValidString(c.in) {
				t.Fatal("test input is not valid UTF-8")
			}
			got := strings.TrimSuffix(CutReason(c.in), "…")
			if len(c.in) <= limit {
				if got != c.in {
					t.Fatalf("input at or under limit changed: %q", got)
				}
				return
			}
			if !utf8.ValidString(got) {
				t.Errorf("result is not valid UTF-8 (len %d)", len(got))
			}
			if len(got) > limit {
				t.Errorf("result is %d bytes, over limit %d", len(got), limit)
			}
			if !strings.HasPrefix(c.in, got) {
				t.Errorf("result is not a prefix of the input")
			}
			if len(got) < limit-3 {
				t.Errorf("result is %d bytes, more than 3 below limit %d", len(got), limit)
			}
			if strings.Trim(c.in, "a") == "" && len(got) != limit {
				t.Errorf("ASCII input cut to %d, want exactly %d", len(got), limit)
			}
		})
	}
}

func TestUTF8CutReasonWholeResultValid(t *testing.T) {
	for _, c := range []string{"é", "€", "😀"} {
		for off := 1; off <= 3; off++ {
			in := strings.Repeat("a", maxReasonLen-off) + strings.Repeat(c, 5)
			got := CutReason(in)
			if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
				t.Errorf("%s off %d: result invalid or lacks ellipsis", c, off)
			}
		}
	}
}
