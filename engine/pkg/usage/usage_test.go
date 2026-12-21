package usage

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDailyTotalsNoFakeData(t *testing.T) {
	store := NewStore("")
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.Local)
	store.Record(Session{
		StartedUnix: now.Add(-time.Hour).Unix(), EndedUnix: now.Unix(),
		UploadBytes: 1000, DownloadBytes: 5000, NodeName: "de",
	})
	store.Record(Session{
		StartedUnix: now.AddDate(0, 0, -2).Unix(),
		EndedUnix:   now.AddDate(0, 0, -2).Add(time.Hour).Unix(),
		UploadBytes: 10, DownloadBytes: 20,
	})
	days := store.DailyTotals(7, now)
	if len(days) != 7 {
		t.Fatalf("want 7 days, got %d", len(days))
	}
	today := days[6]
	if !today.HasData || today.UploadBytes != 1000 || today.DownloadBytes != 5000 || today.Sessions != 1 {
		t.Fatalf("today wrong: %+v", today)
	}
	// Days without sessions: zero and HasData=false, never invented.
	for _, d := range days {
		if d.Date == days[5].Date && (d.HasData || d.UploadBytes != 0 || d.DownloadBytes != 0) {
			t.Fatalf("empty day invented data: %+v", d)
		}
	}
	if !days[4].HasData || days[4].DownloadBytes != 20 {
		t.Fatalf("two-days-ago wrong: %+v", days[4])
	}
	sum := store.Summary(7, 20, now)
	if sum.TodayDownload != 5000 || sum.TotalSessions != 2 || len(sum.RecentSessions) != 2 {
		t.Fatalf("summary wrong: %+v", sum)
	}
	if sum.RecentSessions[0].StartedUnix < sum.RecentSessions[1].StartedUnix {
		t.Fatal("recent sessions must be newest first")
	}
}

func TestCheckpointUpsertAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	store := NewStore(path)
	start := time.Now().Add(-time.Hour).Unix()
	store.Record(Session{ID: "s1", StartedUnix: start, EndedUnix: start + 60, UploadBytes: 10})
	store.Record(Session{ID: "s1", StartedUnix: start, EndedUnix: start + 3600, UploadBytes: 999})
	if got := store.Sessions(); len(got) != 1 || got[0].UploadBytes != 999 {
		t.Fatalf("checkpoint must upsert, got %+v", got)
	}
	if got := NewStore(path).Sessions(); len(got) != 1 {
		t.Fatalf("persistence failed: %+v", got)
	}
	// Instant zero sessions are not history.
	store.Record(Session{StartedUnix: start, EndedUnix: start})
	if len(store.Sessions()) != 1 {
		t.Fatal("zero session recorded")
	}
}
