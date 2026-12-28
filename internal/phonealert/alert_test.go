package phonealert

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

func TestDeployTokenReuseTemplate(t *testing.T) {
	// 7 Dec 23:05 two hours behind UTC is 8 Dec 01:05 UTC: a template that
	// forgets to convert gets both the hour and the day wrong.
	at := time.Date(2026, 12, 7, 23, 5, 59, 0, time.FixedZone("west", -2*60*60))
	a := DeployTokenReuse("0a1b2c", at)

	if got, want := a.Key(), "deploy-token-reuse/0a1b2c"; got != want {
		t.Errorf("Key = %q, want %q", got, want)
	}
	if a.level != LevelCritical {
		t.Errorf("level = %q, want %q", a.level, LevelCritical)
	}
	if want := "Birdcage: a deploy token was used twice"; a.title != want {
		t.Errorf("title = %q, want %q", a.title, want)
	}
	want := "A deploy token was presented a second time at 01:05 UTC on 8 Dec and was refused. " +
		"If you did not paste the command twice, someone has a copy of it. " +
		"Check the newest agent on the dashboard; the server log has the details."
	if a.text != want {
		t.Errorf("text = %q\nwant   %q", a.text, want)
	}
}

func TestPA09_NoOutsideTextInAnAlert(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, answer(200)), l.serve(appriseHost, answer(200))
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport(), PublicURL: "https://birdcage.example.net"})

		a := DeployTokenReuse("x\"\n<b>EVIL", time.Now())
		if !strings.Contains(a.Key(), "EVIL") {
			t.Fatalf("Key = %q: the planted subject never reached the alert", a.Key())
		}
		s.Offer(a)
		synctest.Wait()
		for name, srv := range map[string]*server{"ntfy": ntfy, "apprise": apprise} {
			srv.wantCount(t, 1, name)
			if body := srv.requests()[0].Body; strings.Contains(body, "EVIL") {
				t.Errorf("%s: the outside string is in the request body: %s", name, body)
			}
		}
	})
}

func TestPA09_CapsCutOnACharacter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, answer(200)), l.serve(appriseHost, answer(200))
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport()})

		a := warningAlert("long")
		a.title, a.text = strings.Repeat("é", 101), strings.Repeat("日", 501)
		s.Offer(a)
		synctest.Wait()
		ntfy.wantCount(t, 1, "ntfy")
		apprise.wantCount(t, 1, "apprise")
		n, p := ntfy.requests()[0], apprise.requests()[0]
		for _, c := range []struct {
			name string
			got  any
			char string
			want int
		}{
			{"ntfy title", n.fields(t)["title"], "é", 100},
			{"ntfy message", n.fields(t)["message"], "日", 500},
			{"apprise title", p.fields(t)["title"], "é", 100},
			{"apprise body", strings.TrimRight(p.fields(t)["body"].(string), "\n"), "日", 500},
		} {
			got, _ := c.got.(string)
			if got != strings.Repeat(c.char, c.want) {
				t.Errorf("%s has %d characters, want exactly the first %d: %q", c.name, utf8.RuneCountInString(got), c.want, got)
			}
		}
		// encoding/json replaces a broken character, so look at the bytes.
		if !utf8.ValidString(n.Body) || !utf8.ValidString(p.Body) || strings.Contains(n.Body+p.Body, "�") {
			t.Error("a request body holds a character cut in two")
		}
	})
}

func TestPA09_UnknownKindIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})

		madeUp := warningAlert("a")
		madeUp.kind = "made-up"
		for name, a := range map[string]Alert{"zero": {}, "made-up kind": madeUp} {
			if s.Offer(a) {
				t.Errorf("%s: Offer returned true, want false", name)
			}
		}
		synctest.Wait()
		ntfy.wantCount(t, 0, "after refused alerts")

		if !s.Offer(reuse("s1")) {
			t.Error("a known kind: Offer returned false, want true")
		}
		synctest.Wait()
		ntfy.wantCount(t, 1, "after a known kind")
	})
}

func TestPA09_LinkComesFromTheSetting(t *testing.T) {
	for _, r := range []struct{ name, publicURL, want string }{
		{"https", "https://birdcage.example.net", "https://birdcage.example.net/"},
		{"https with a slash", "https://birdcage.example.net/", "https://birdcage.example.net/"},
		{"http", "http://birdcage.example.net", ""},
		{"empty", "", ""},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				ntfy := l.serve(ntfyHost, answer(200))
				s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), PublicURL: r.publicURL})
				s.Offer(reuse("s1"))
				synctest.Wait()
				ntfy.wantCount(t, 1, "ntfy")
				click, present := ntfy.requests()[0].fields(t)["click"]
				if r.want == "" && present {
					t.Errorf("click = %v, want no click field", click)
				}
				if r.want != "" && click != r.want {
					t.Errorf("click = %v, want %q", click, r.want)
				}
			})
		})
	}
}
