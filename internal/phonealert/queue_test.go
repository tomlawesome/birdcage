package phonealert

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// gaps is the time between one request and the next.
func gaps(got []request) []time.Duration {
	var out []time.Duration
	for i := 1; i < len(got); i++ {
		out = append(out, got[i].At.Sub(got[i-1].At))
	}
	return out
}

func TestPA05_RetryThenDeliver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(500), answer(500), answer(200))
		var asked []time.Duration
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{
			Transport: l.transport(),
			// A second more than asked, so a wait that skipped Jitter shows.
			Jitter: func(d time.Duration) time.Duration {
				asked = append(asked, d)
				return d + time.Second
			},
		})
		s.Offer(reuse("s1"))
		advance(10 * time.Minute)
		ntfy.wantCount(t, 3, "500, 500, 200")
		if want := []time.Duration{5 * time.Second, 30 * time.Second}; !slices.Equal(asked, want) {
			t.Errorf("Jitter was asked about %v, want %v", asked, want)
		}
		if got, want := gaps(ntfy.requests()), []time.Duration{6 * time.Second, 31 * time.Second}; !slices.Equal(got, want) {
			t.Errorf("waits = %v, want %v (what Jitter returned)", got, want)
		}
		st := s.Status(time.Now()).Ntfy
		wantHealthy(t, "ntfy", st)
		if st.Dropped24h != 0 {
			t.Errorf("dropped_24h = %d, want 0", st.Dropped24h)
		}
	})
}

func TestPA05_WaitsVaryByUpToAFifth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(500))
		s := New(mustLoad(t, ntfyEnv(t)), Options{Log: (&logBuffer{}).logger(), Transport: l.transport()})
		s.Start()
		const alerts = 10
		for i := range alerts {
			s.Offer(reuse(fmt.Sprint(i)))
		}
		advance(14 * time.Minute)
		s.Stop(t.Context())
		ntfy.wantCount(t, 3*alerts, "ten alerts of three attempts")
		varied := false
		for i, r := range slices.Collect(slices.Chunk(ntfy.requests(), 3)) {
			for j, nominal := range []time.Duration{5 * time.Second, 30 * time.Second} {
				got := gaps(r)[j]
				if got < nominal*8/10 || got > nominal*12/10 {
					t.Errorf("alert %d: wait %d was %s, want %s changed by at most 20%%", i, j+1, got, nominal)
				}
				varied = varied || got != nominal
			}
		}
		if !varied {
			t.Error("every wait was exactly 5 or 30 seconds, want them changed at random")
		}
	})
}

// TestPA05_WhatIsRetried is the page's list for ntfy: three attempts for a
// fault that may heal, one for an answer that will not change.
func TestPA05_WhatIsRetried(t *testing.T) {
	for _, r := range []struct {
		name   string
		handle http.HandlerFunc // nil: the connection is refused
		tries  int
		reason string
	}{
		{"408", answer(408), 3, "refused-status"},
		{"429", answer(429), 3, "rate-limited"},
		{"503", answer(503), 3, "server-error"},
		{"no answer", neverAnswer, 3, "timed-out"},
		{"connection refused", nil, 3, "cannot-connect"},
		{"400", answer(400), 1, "refused-status"},
		{"404", answer(404), 1, "not-found"},
		{"201", answer(201), 1, "refused-status"},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				if r.handle != nil {
					l.serve(ntfyHost, r.handle)
				}
				s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
				s.Offer(reuse("s1"))
				advance(10 * time.Minute)
				if got := l.dialCount(ntfyHost); got != r.tries {
					t.Errorf("%d attempts, want %d", got, r.tries)
				}
				st := s.Status(time.Now()).Ntfy
				wantFailing(t, "ntfy", st, r.reason)
				if st.Dropped24h != 1 {
					t.Errorf("dropped_24h = %d, want 1", st.Dropped24h)
				}
			})
		})
	}
}

func TestPA05_403TriedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(403))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		advance(5 * time.Minute)
		ntfy.wantCount(t, 1, "after a 403")
		st := s.Status(time.Now()).Ntfy
		wantFailing(t, "ntfy", st, "token-refused")
		if num(st.Status) != 403 {
			t.Errorf("status = %d, want 403", num(st.Status))
		}
	})
}

func TestPA05_RetryAfter(t *testing.T) {
	for _, r := range []struct {
		after string
		want  time.Duration
	}{
		{"45", 45 * time.Second},
		{"600", 60 * time.Second},
		{"2", 5 * time.Second},
	} {
		t.Run(r.after, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				ntfy := l.serve(ntfyHost, answerRetryAfter(429, r.after), answer(200))
				s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
				s.Offer(reuse("s1"))
				advance(5 * time.Minute)
				ntfy.wantCount(t, 2, "429 then 200")
				if got := gaps(ntfy.requests())[0]; got != r.want {
					t.Errorf("waited %s, want %s", got, r.want)
				}
			})
		})
	}
}

func TestPA05_OldAlertIsDropped(t *testing.T) {
	for _, r := range []struct {
		name          string
		age           time.Duration
		sent, dropped int
	}{
		{"queued 15 minutes and 1 second ago", 15*time.Minute + time.Second, 0, 1},
		{"queued 15 minutes ago", 15 * time.Minute, 1, 0},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				gate := make(chan struct{})
				ntfy := l.serve(ntfyHost, answerAfter(gate, 200), answer(200))
				var ahead atomic.Int64
				now := func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
				s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Now: now})
				s.Offer(reuse("first"))
				synctest.Wait() // the worker is held on the first alert
				s.Offer(reuse("second"))
				ahead.Store(int64(r.age))
				close(gate)
				synctest.Wait()
				ntfy.wantCount(t, 1+r.sent, "after the first alert was let go")
				if got := s.Status(now()).Ntfy.Dropped24h; got != r.dropped {
					t.Errorf("dropped_24h = %d, want %d", got, r.dropped)
				}
			})
		})
	}
}

func TestPA07_SameKeyOncePerHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		advance(time.Minute)
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "the same key a minute later")
		if got := s.Status(time.Now()).Ntfy.Repeats; got != 1 {
			t.Errorf("repeats = %d, want 1", got)
		}
		s.Offer(reuse("s2"))
		synctest.Wait()
		ntfy.wantCount(t, 2, "another key inside the hour")

		advance(59*time.Minute - time.Second)
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 2, "the same key a second before the hour")
		advance(time.Second)
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 3, "the same key at 60 minutes")
		if got := s.Status(time.Now()).Ntfy.Dropped24h; got != 0 {
			t.Errorf("dropped_24h = %d, want 0: a repeat is not a drop", got)
		}
	})
}

func TestPA07_FailedSendDoesNotStartTheHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(403), answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "the send that fails")
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 2, "the same key after a failure")
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 2, "the same key after the success")
	})
}

func TestPA07_SameKeyWhileQueuedIsOnlyCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		gate := make(chan struct{})
		// The first send fails, so the hour never starts and only the
		// in-flight rule can hold the second offer back.
		ntfy := l.serve(ntfyHost, answerAfter(gate, 403), answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "the first offer")
		s.Offer(reuse("s1"))
		close(gate)
		advance(time.Minute)
		ntfy.wantCount(t, 1, "a second offer while the first was being sent")
		if got := s.Status(time.Now()).Ntfy.Repeats; got != 1 {
			t.Errorf("repeats = %d, want 1", got)
		}
	})
}

func TestPA07_HourIsPerChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, answer(200)), l.serve(appriseHost, answer(500), answer(200))
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "first offer, ntfy")
		apprise.wantCount(t, 1, "first offer, apprise")
		s.Offer(reuse("s1"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "second offer, ntfy")
		apprise.wantCount(t, 2, "second offer, apprise")
		s.Offer(reuse("s1"))
		synctest.Wait()
		apprise.wantCount(t, 2, "third offer, apprise")
	})
}

func TestPA07_BurstOfWarnings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, answer(200)), l.serve(appriseHost, answer(200))
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport(), PublicURL: "https://birdcage.example.net"})
		var five []string
		for i := range 20 {
			a := warningAlert(fmt.Sprint("w", i))
			if i < 5 {
				five = append(five, a.title)
			}
			s.Offer(a)
			advance(3 * time.Second)
		}
		// One minute in; the window began with the first warning.
		advance(9*time.Minute - time.Second)
		for name, srv := range map[string]*server{"ntfy": ntfy, "apprise": apprise} {
			if got := srv.titles(t); !slices.Equal(got, five) {
				t.Fatalf("%s: sent %q before the window ended, want the first five %q", name, got, five)
			}
		}
		advance(time.Second)
		ntfy.wantCount(t, 6, "ntfy when the window ends")
		apprise.wantCount(t, 6, "apprise when the window ends")
		const title, text = "Birdcage: more alerts were held back", "15 more alerts were held back. Open the dashboard."
		const link = "https://birdcage.example.net/"
		if got, want := ntfy.requests()[5].fields(t), (map[string]any{
			"topic": "birdcage-alerts", "title": title, "message": text,
			"priority": 4.0, "tags": []any{"warning"}, "click": link,
		}); !reflect.DeepEqual(got, want) {
			t.Errorf("ntfy summary = %v\nwant           %v", got, want)
		}
		if got, want := apprise.requests()[5].fields(t), (map[string]any{
			"title": title, "body": text + "\n" + link, "type": "warning", "format": "text",
		}); !reflect.DeepEqual(got, want) {
			t.Errorf("apprise summary = %v\nwant              %v", got, want)
		}
		if got := s.Status(time.Now()).Ntfy.Dropped24h; got != 0 {
			t.Errorf("dropped_24h = %d, want 0: a held-back alert is not a drop", got)
		}

		// The next warning opens a new window.
		s.Offer(warningAlert("later"))
		synctest.Wait()
		ntfy.wantCount(t, 7, "a warning after the window")
		advance(time.Hour)
		ntfy.wantCount(t, 7, "a window with one warning has no summary")
	})
}

// TestPA07_SecondBurstIsSummarised: the summary is outside the hourly limit
// too, so a second one 10 minutes later is not taken for a repeat.
func TestPA07_SecondBurstIsSummarised(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		for round, want := range []string{"2 more", "3 more"} {
			for i := range 7 + round {
				s.Offer(warningAlert(fmt.Sprint(round, "-", i)))
			}
			advance(10 * time.Minute)
			ntfy.wantCount(t, 6*(round+1), "five and a summary in each window")
			got := ntfy.requests()
			if text, _ := got[len(got)-1].fields(t)["message"].(string); !strings.HasPrefix(text, want) {
				t.Errorf("summary %d = %q, want it to start %q", round+1, text, want)
			}
		}
	})
}

func TestPA07_CriticalIsNotHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		critical := reuse("").title
		var want []string
		for i := range 20 {
			// One before the five are used up, one after.
			if i == 2 || i == 10 {
				before := len(ntfy.requests())
				s.Offer(reuse(fmt.Sprint(i)))
				synctest.Wait()
				ntfy.wantCount(t, before+1, "a critical alert, at once")
				want = append(want, critical)
			}
			a := warningAlert(fmt.Sprint("w", i))
			s.Offer(a)
			if i < 5 {
				want = append(want, a.title)
			}
			advance(3 * time.Second)
		}
		if got := ntfy.titles(t); !slices.Equal(got, want) {
			t.Errorf("sent %q\nwant %q", got, want)
		}
	})
}

func TestPA07_FullQueueDropsAndCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		gate := make(chan struct{})
		ntfy := l.serve(ntfyHost, answerAfter(gate, 200), answer(200))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("held"))
		synctest.Wait()
		ntfy.wantCount(t, 1, "the worker is held")

		before := time.Now()
		for i := range 101 {
			if got, want := s.Offer(reuse(fmt.Sprint(i))), i < 100; got != want {
				t.Errorf("offer %d with the worker held: %t, want %t", i+1, got, want)
			}
		}
		if waited := time.Since(before); waited != 0 {
			t.Errorf("the offers took %s, want them to return at once", waited)
		}
		if got := s.Status(time.Now()).Ntfy.Dropped24h; got != 1 {
			t.Errorf("dropped_24h = %d, want 1", got)
		}
		close(gate)
		synctest.Wait()
		ntfy.wantCount(t, 101, "after the worker is let go")
	})
}

func TestPA10_StopReturnsWithinTheDrainTime(t *testing.T) {
	stop := func(s *running) (int, time.Duration) {
		before := time.Now()
		n := s.stop()
		return n, time.Since(before)
	}
	t.Run("a server that never answers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newLab(t)
			ntfy := l.serve(ntfyHost, neverAnswer)
			s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
			for i := range 50 {
				s.Offer(reuse(fmt.Sprint(i)))
			}
			synctest.Wait()
			dropped, took := stop(s)
			if took > 5*time.Second {
				t.Errorf("Stop took %s, want at most 5s", took)
			}
			if dropped != 50 {
				t.Errorf("Stop reported %d dropped, want 50", dropped)
			}
			if s.Offer(reuse("late")) {
				t.Error("Offer after Stop returned true, want false")
			}
			advance(time.Hour)
			ntfy.wantCount(t, 1, "after Stop")
		})
	})
	t.Run("a wait to try again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newLab(t)
			l.serve(ntfyHost, answerRetryAfter(503, "60"))
			s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
			s.Offer(reuse("s1"))
			synctest.Wait()
			dropped, took := stop(s)
			if took > 5*time.Second || dropped != 1 {
				t.Errorf("Stop took %s and reported %d dropped, want at most 5s and 1", took, dropped)
			}
		})
	})
	t.Run("a server that answers in a second", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newLab(t)
			ntfy := l.serve(ntfyHost, func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(time.Second)
				answer(200)(w, r)
			})
			s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
			for i := range 3 {
				s.Offer(reuse(fmt.Sprint(i)))
			}
			dropped, took := stop(s)
			if dropped != 0 || took != 3*time.Second {
				t.Errorf("Stop took %s and reported %d dropped, want 3s and 0", took, dropped)
			}
			ntfy.wantCount(t, 3, "the drain delivers what it can")
		})
	})
}

func TestNilServiceIsSafe(t *testing.T) {
	var s *Service
	if s.Offer(reuse("s1")) {
		t.Error("Offer returned true, want false")
	}
	if got := toJSON(t, s.Status(time.Now())); got != `{"ntfy":`+offChannel+`,"apprise":`+offChannel+`}` {
		t.Errorf("Status = %s, want both channels not set up", got)
	}
	if got := s.Stop(context.Background()); got != 0 {
		t.Errorf("Stop = %d, want 0", got)
	}
	res, err := s.Test(context.Background(), nil, "admin")
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if got := toJSON(t, res); got != `{"ntfy":`+notSetUp+`,"apprise":`+notSetUp+`}` {
		t.Errorf("Test = %s, want not set up for both", got)
	}
}

// The specification's own JSON for a channel that is not set up.
const (
	offChannel = `{"configured":false,"host":null,"topic":null,"last_success_at":null,"last_failure_at":null,"failing_since":null,"reason":null,"status":null,"dropped_24h":0}`
	notSetUp   = `{"result":"not-set-up","reason":"not-set-up","status":null}`
)
