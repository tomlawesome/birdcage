package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite "modernc.org/sqlite"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 1, review finding: on SQLite the hourly alert prune read
// alerts by INTEGER PRIMARY KEY and the malformed-timestamp probe scanned
// the whole table, so every run walked every row while SQLite's single
// connection made ingest queue behind it. Spec, Failure and safety:
// "Concurrent ingest waits at most one batch."
//
// These tests capture the SQL RunRetention really sends (no seam in the
// code: a tracing wrapper around the SQLite driver, see tracedCopy), ask
// SQLite for EXPLAIN QUERY PLAN of each alerts query, and check how the
// alerts table is read. SQLite only; they skip against Postgres.
//
// SQLite exposes no rows-touched counter through this driver, so item 2
// of the brief (a behavioural count) is not practical; the plan rules
// below stand in for it:
//
//   - every alerts read goes through an index on received_at (never a
//     SCAN, never the rowid);
//   - a run with nothing due must not read upward from the cutoff through
//     an ordinary index, which walks every recent alert: it needs an
//     upper-bounded range (received_at<?) or a partial index;
//   - the prune's protected = 0 test must be inside the index (a partial
//     index, or protected in the seek), so protected old alerts are not
//     read again by every run;
//   - the hourly look for undecided alerts goes through idx_alerts_undecided
//     by name: any other received_at index walks every alert (issue #235).

// --- capturing the real SQL -------------------------------------------

type tracedQuery struct {
	sql  string
	args []any
}

type queryTrace struct {
	mu      sync.Mutex
	on      bool
	queries []tracedQuery
}

func (q *queryTrace) record(query string, args []driver.NamedValue) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.on {
		return
	}
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	q.queries = append(q.queries, tracedQuery{sql: query, args: vals})
}

type tracingConnector struct {
	driver.Connector
	trace *queryTrace
}

func (c tracingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	inner, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &tracingConn{Conn: inner, trace: c.trace}, nil
}

// tracingConn forwards every optional interface the SQLite driver's
// connections implement and records each query with its arguments.
type tracingConn struct {
	driver.Conn
	trace *queryTrace
}

func (c *tracingConn) Unwrap() driver.Conn { return c.Conn }

func (c *tracingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.trace.record(query, args)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *tracingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *tracingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

func (c *tracingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c *tracingConn) Ping(ctx context.Context) error {
	return c.Conn.(driver.Pinger).Ping(ctx)
}

func (c *tracingConn) ResetSession(ctx context.Context) error {
	return c.Conn.(driver.SessionResetter).ResetSession(ctx)
}

func (c *tracingConn) IsValid() bool { return c.Conn.(driver.Validator).IsValid() }

// tracedCopy opens a second handle on database's file whose queries are
// recorded. Both handles use one SQLite file; database stays idle while the
// copy runs.
func tracedCopy(t *testing.T, database *db.DB) (*db.DB, *queryTrace) {
	t.Helper()
	var path string
	if err := database.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil || path == "" {
		t.Fatalf("find the database file: %q, %v", path, err)
	}
	base, err := sqlite.NewConnector(path + "?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	trace := &queryTrace{}
	sqlDB := sql.OpenDB(tracingConnector{Connector: base, trace: trace})
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return &db.DB{DB: sqlDB, Engine: db.SQLite}, trace
}

// --- plans ---------------------------------------------------------------

type alertPlan struct {
	sql   string
	lines []string // plan lines that read the alerts table
}

func (p alertPlan) String() string {
	return fmt.Sprintf("%s\n    plan: %s", strings.Join(strings.Fields(p.sql), " "), strings.Join(p.lines, " | "))
}

// nothingDuePlans seeds nothing itself: it runs RunRetention once (which
// does the one-off backfill), then runs it again with recording on and
// returns the plan of every SELECT that reads alerts. The second run is
// the steady-state hourly one.
func nothingDuePlans(t *testing.T, database *db.DB, p RetentionPolicy) []alertPlan {
	t.Helper()
	if database.Engine != db.SQLite {
		t.Skip("EXPLAIN QUERY PLAN is SQLite's; Postgres has its own planner")
	}
	traced, trace := tracedCopy(t, database)
	if _, err := RunRetention(context.Background(), traced, p, keepClock(t)); err != nil {
		t.Fatalf("first RunRetention: %v", err)
	}
	trace.mu.Lock()
	trace.on = true
	trace.mu.Unlock()
	if _, err := RunRetention(context.Background(), traced, p, keepClock(t)); err != nil {
		t.Fatalf("second RunRetention: %v", err)
	}
	trace.mu.Lock()
	trace.on = false
	queries := trace.queries
	trace.mu.Unlock()

	var plans []alertPlan
	seen := map[string]bool{}
	for _, q := range queries {
		s := strings.TrimSpace(q.sql)
		if !strings.HasPrefix(strings.ToUpper(s), "SELECT") || !regexp.MustCompile(`(?i)\bFROM\s+alerts\b`).MatchString(s) || seen[s] {
			continue
		}
		seen[s] = true
		rows, err := database.Query("EXPLAIN QUERY PLAN "+s, q.args...)
		if err != nil {
			t.Fatalf("EXPLAIN QUERY PLAN %s: %v", s, err)
		}
		ap := alertPlan{sql: s}
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				_ = rows.Close()
				t.Fatalf("scan plan: %v", err)
			}
			if regexp.MustCompile(`\balerts\b`).MatchString(detail) {
				ap.lines = append(ap.lines, detail)
			}
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("close plan: %v", err)
		}
		plans = append(plans, ap)
	}
	if len(plans) < 2 {
		t.Fatalf("captured %d SELECTs on alerts during a steady-state run, want the prune read and the timestamp probe (at least 2)", len(plans))
	}
	return plans
}

var usingIndex = regexp.MustCompile(`USING (?:COVERING )?INDEX (\S+)`)

// indexSQL returns the CREATE INDEX text for name, "" if none.
func indexSQL(t *testing.T, database *db.DB, name string) string {
	t.Helper()
	var s sql.NullString
	if err := database.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?`, name).Scan(&s); err != nil {
		t.Fatalf("read index %s: %v", name, err)
	}
	return s.String
}

// planIndex is one alerts line of a plan resolved to its index.
type planIndex struct {
	line    string
	name    string
	ddl     string
	partial bool
}

// indexedReads checks the rule of item 1 on plan p and returns the indexes
// it reads alerts through. Failures are reported against the plan lines.
func indexedReads(t *testing.T, database *db.DB, p alertPlan) []planIndex {
	t.Helper()
	var out []planIndex
	if len(p.lines) == 0 {
		t.Errorf("no plan line reads alerts:\n  %s", p)
		return nil
	}
	for _, line := range p.lines {
		if strings.Contains(line, "SCAN alerts") {
			t.Errorf("alerts is read by a full scan: %q\n  %s", line, p)
			continue
		}
		if strings.Contains(line, "USING INTEGER PRIMARY KEY") {
			t.Errorf("alerts is read by rowid, not a received_at index: %q\n  %s", line, p)
			continue
		}
		m := usingIndex.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("alerts is not read through an index: %q\n  %s", line, p)
			continue
		}
		ddl := indexSQL(t, database, m[1])
		if !regexp.MustCompile(`(?is)\bON\s+alerts\s*\([^)]*\breceived_at\b`).MatchString(ddl) {
			t.Errorf("index %s is not on received_at (%s): %q\n  %s", m[1], ddl, line, p)
			continue
		}
		out = append(out, planIndex{line: line, name: m[1], ddl: ddl, partial: regexp.MustCompile(`(?is)\)\s*WHERE\b`).MatchString(ddl)})
	}
	return out
}

// checkUndecidedReads requires that the steady-state run looks for undecided
// alerts and that every such read uses idx_alerts_undecided. Statistics taken
// while every alert was undecided make the ordinary received_at index look as
// good, and that one walks every alert each hour.
func checkUndecidedReads(t *testing.T, database *db.DB, plans []alertPlan) {
	t.Helper()
	found := false
	for _, p := range plans {
		if !regexp.MustCompile(`(?i)\bprotected_decided\s*=\s*0\b`).MatchString(p.sql) {
			continue
		}
		found = true
		for _, ix := range indexedReads(t, database, p) {
			if ix.name != "idx_alerts_undecided" {
				t.Errorf("undecided alerts are read through %s, want idx_alerts_undecided: %q\n  %s", ix.name, ix.line, p)
			}
		}
	}
	if !found {
		t.Error("no captured alerts query filters on protected_decided = 0; every run must look for undecided alerts")
	}
}

// seedProtectedOld stores n protected alerts older than any cutoff in the tests.
func seedProtectedOld(t *testing.T, database *db.DB, n int) {
	t.Helper()
	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	at := keepAgo(t, 1000, 0)
	insertChunked(t, tx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected) VALUES `,
		`('protected-old', ?, 22, 'ssh', ?, ?, 0, 1)`, n, func(i int) []any {
			return []any{addrLAN, rawCreds, ts(at.Add(time.Duration(i) * time.Millisecond))}
		})
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

var planPolicy = RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}

// 1. Every query the alert prune and the timestamp probe run reads alerts
// through an index on received_at.
func TestPruneAndProbeReadAlertsThroughAReceivedAtIndex(t *testing.T) {
	for _, analyze := range []bool{false, true} {
		t.Run(fmt.Sprintf("analyze=%v", analyze), func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				if database.Engine != db.SQLite {
					t.Skip("SQLite plans only")
				}
				seedManyAlerts(t, database, 2000, "recent", keepAgo(t, 2, 0))
				seedProtectedOld(t, database, 500)
				if analyze {
					if _, err := database.Exec(`ANALYZE`); err != nil {
						t.Fatalf("ANALYZE: %v", err)
					}
				}
				plans := nothingDuePlans(t, database, planPolicy)
				for _, p := range plans {
					t.Logf("plan: %s", p)
					indexedReads(t, database, p)
				}
				checkUndecidedReads(t, database, plans)
			})
		})
	}
}

// 2. A run with nothing due must not walk every recent alert. Rows touched
// cannot be counted through this driver, so the plan stands in: no alerts
// read may run upward from the cutoff through an ordinary (non-partial)
// index, which visits every alert newer than the cutoff.
func TestPruneWithNothingDueDoesNotWalkEveryRecentAlert(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("SQLite plans only")
		}
		seedManyAlerts(t, database, 20000, "recent", keepAgo(t, 2, 0))
		seedProtectedOld(t, database, 50)
		plans := nothingDuePlans(t, database, planPolicy)
		checkUndecidedReads(t, database, plans)
		for _, p := range plans {
			t.Logf("plan: %s", p)
			for _, ix := range indexedReads(t, database, p) {
				paren := ""
				if i := strings.Index(ix.line, "("); i >= 0 {
					paren = ix.line[i:]
				}
				lower := regexp.MustCompile(`received_at>=?\?`).MatchString(paren)
				upper := regexp.MustCompile(`received_at<=?\?`).MatchString(paren)
				if lower && !upper && !ix.partial {
					t.Errorf("a run with 20,000 recent alerts and nothing due reads every one of them through %s: %q\n  %s",
						ix.name, ix.line, p)
				}
			}
		}
	})
}

// 3. With 5,000 protected alerts older than the cutoff and nothing due,
// the prune's read must exclude protected rows inside the index (a partial
// index on protected = 0, or protected in the seek), so each run does not
// read them all again.
func TestPruneDoesNotRereadProtectedOldAlertsEveryRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("SQLite plans only")
		}
		seedProtectedOld(t, database, 5000)
		seedManyAlerts(t, database, 100, "recent", keepAgo(t, 2, 0))
		found := false
		plans := nothingDuePlans(t, database, planPolicy)
		checkUndecidedReads(t, database, plans)
		for _, p := range plans {
			t.Logf("plan: %s", p)
			if !regexp.MustCompile(`(?i)\bprotected\s*=\s*0\b`).MatchString(p.sql) {
				continue // the probe; it does not filter on protected
			}
			found = true
			for _, ix := range indexedReads(t, database, p) {
				partialOnProtected := ix.partial && regexp.MustCompile(`(?is)\)\s*WHERE\b.*\bprotected\b`).MatchString(ix.ddl)
				seeksProtected := regexp.MustCompile(`protected=\?`).MatchString(ix.line)
				if !partialOnProtected && !seeksProtected {
					t.Errorf("the prune read passes over all 5,000 protected old alerts each run: %s is not partial on protected and the plan does not seek protected\n  %s",
						ix.name, p)
				}
			}
		}
		if !found {
			t.Error("no captured alerts query filters on protected = 0; the prune must exclude protected rows in SQL")
		}
	})
}
