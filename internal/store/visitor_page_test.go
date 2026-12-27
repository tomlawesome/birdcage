package store

// Tests for ListVisitorsPage (#235, part A): the page carries the total
// number of addresses in the range, whatever the cursor and the limit.
// Own file: ListVisitorsPage and VisitorPage do not exist until the
// change is built, and this keeps visitor_test.go compiling meanwhile.

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

func seedFourVisitors(t *testing.T, database *db.DB) time.Time {
	t.Helper()
	ips := []string{"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4"}
	times := []string{"2026-09-12T10:00:00Z", "2026-09-12T11:00:00Z", "2026-09-12T12:00:00Z", "2026-09-12T13:00:00Z"}
	for i, ip := range ips {
		insertAlertRaw(t, database, "canary-lan", ip, 22, "ssh", `{}`, times[i])
	}
	return mustParse(t, "2026-09-12T14:00:00Z")
}

func TestListVisitorsPageTotalIsEveryAddressOnEveryPage(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := seedFourVisitors(t, database)
		filter := VisitorFilter{Since: now.Add(-24 * time.Hour), Until: now, Limit: 2}

		page1, err := ListVisitorsPage(context.Background(), database, now, filter, nil)
		if err != nil {
			t.Fatalf("page1: %v", err)
		}
		if len(page1.Visitors) != 2 || page1.Total != 4 {
			t.Fatalf("page1: %d visitors, Total %d; want 2 visitors, Total 4", len(page1.Visitors), page1.Total)
		}

		last := page1.Visitors[1]
		filter.Before, filter.BeforeIP = last.LastAt, last.SourceIP
		page2, err := ListVisitorsPage(context.Background(), database, now, filter, nil)
		if err != nil {
			t.Fatalf("page2: %v", err)
		}
		if len(page2.Visitors) != 2 || page2.Visitors[0].SourceIP != "203.0.113.2" {
			t.Fatalf("page2 = %+v, want [203.0.113.2, 203.0.113.1]", page2.Visitors)
		}
		if page2.Total != 4 {
			t.Errorf("page2 Total = %d, want 4 (the cursor must not shrink the total)", page2.Total)
		}

		// A look-ahead read, as the API makes it, gives the same total.
		filter.Before, filter.BeforeIP, filter.LookAhead = time.Time{}, "", true
		ahead, err := ListVisitorsPage(context.Background(), database, now, filter, nil)
		if err != nil {
			t.Fatalf("look-ahead: %v", err)
		}
		if ahead.Total != 4 {
			t.Errorf("look-ahead Total = %d, want 4", ahead.Total)
		}
	})
}

func TestListVisitorsPageTotalCountsAddressesInTheRangeOnce(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		// Outside the 24 h range: not counted.
		insertAlertRaw(t, database, "canary-lan", "203.0.113.9", 22, "ssh", `{}`, "2026-09-01T10:00:00Z")
		// One address with three hits counts once.
		insertAlertRaw(t, database, "canary-lan", "203.0.113.1", 22, "ssh", `{}`, "2026-09-12T10:00:00Z")
		insertAlertRaw(t, database, "canary-srv", "203.0.113.1", 21, "ftp", `{}`, "2026-09-12T10:05:00Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.1", 22, "ssh", `{}`, "2026-09-12T10:06:00Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.2", 22, "ssh", `{}`, "2026-09-12T11:00:00Z")

		now := mustParse(t, "2026-09-12T14:00:00Z")
		page, err := ListVisitorsPage(context.Background(), database, now, VisitorFilter{Since: now.Add(-24 * time.Hour), Until: now, Limit: 1}, nil)
		if err != nil {
			t.Fatalf("ListVisitorsPage: %v", err)
		}
		if page.Total != 2 || len(page.Visitors) != 1 {
			t.Errorf("Total = %d with %d visitors; want Total 2 and 1 visitor", page.Total, len(page.Visitors))
		}
	})
}

func TestListVisitorsPageEmptyRangeHasTotalZero(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := mustParse(t, "2026-09-12T14:00:00Z")
		page, err := ListVisitorsPage(context.Background(), database, now, VisitorFilter{Since: now.Add(-time.Hour), Until: now}, nil)
		if err != nil {
			t.Fatalf("ListVisitorsPage: %v", err)
		}
		if page.Total != 0 || len(page.Visitors) != 0 {
			t.Errorf("page = %+v, want empty with Total 0", page)
		}
	})
}

func TestListVisitorsStillReturnsThePageRows(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := seedFourVisitors(t, database)
		filter := VisitorFilter{Since: now.Add(-24 * time.Hour), Until: now, Limit: 3}
		plain, err := ListVisitors(context.Background(), database, now, filter, nil)
		if err != nil {
			t.Fatalf("ListVisitors: %v", err)
		}
		page, err := ListVisitorsPage(context.Background(), database, now, filter, nil)
		if err != nil {
			t.Fatalf("ListVisitorsPage: %v", err)
		}
		if len(plain) != 3 || len(page.Visitors) != 3 {
			t.Fatalf("got %d and %d visitors, want 3 and 3", len(plain), len(page.Visitors))
		}
		for i := range plain {
			if plain[i].SourceIP != page.Visitors[i].SourceIP {
				t.Errorf("row %d: ListVisitors %s, ListVisitorsPage %s", i, plain[i].SourceIP, page.Visitors[i].SourceIP)
			}
		}
	})
}
