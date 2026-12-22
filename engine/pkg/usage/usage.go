// Package usage records real connection sessions and traffic volume
// (wave 1.3.0) for the in-app daily chart and history.
//
// Honesty rules: only bytes the engine actually measured through the
// tunnel are recorded; a day with no session is reported as zero with
// HasData=false so the UI can show "بدون داده" instead of inventing a
// bar. Nothing leaves the device; the store is a local 0600 JSON file.
package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// MaxSessions bounds the history file (about a year of daily use).
const MaxSessions = 1000

// Session is one finished (or checkpointed) connection.
type Session struct {
	// ID lets the engine checkpoint a live session (crash-safe totals)
	// and later finalize the same record instead of duplicating it.
	ID            string `json:"id,omitempty"`
	StartedUnix   int64  `json:"started_unix"`
	EndedUnix     int64  `json:"ended_unix"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	NodeName      string `json:"node_name,omitempty"`
	Personal      bool   `json:"personal,omitempty"`
}

// DayTotal is one calendar day (local time) of measured usage.
type DayTotal struct {
	Date          string `json:"date"` // YYYY-MM-DD local
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	Sessions      int    `json:"sessions"`
	HasData       bool   `json:"has_data"`
}

// Summary is what the UI chart/history renders.
type Summary struct {
	Days             []DayTotal `json:"days"`
	RecentSessions   []Session  `json:"recent_sessions"`
	TodayUpload      int64      `json:"today_upload_bytes"`
	TodayDownload    int64      `json:"today_download_bytes"`
	TotalSessions    int        `json:"total_sessions"`
	TotalUpload      int64      `json:"total_upload_bytes"`
	TotalDownload    int64      `json:"total_download_bytes"`
	CurrentUpload    int64      `json:"current_upload_bytes,omitempty"`
	CurrentDownload  int64      `json:"current_download_bytes,omitempty"`
	CurrentSinceUnix int64      `json:"current_since_unix,omitempty"`
}

// Store persists sessions. Corrupt/missing file = empty history (usage
// is statistics, not credentials; losing it must never block connecting).
type Store struct {
	mu       sync.Mutex
	path     string
	sessions []Session
	now      func() time.Time
}

// NewStore loads the store at path (empty path = in-memory).
func NewStore(path string) *Store {
	s := &Store{path: path, now: time.Now}
	if path == "" {
		return s
	}
	if raw, err := os.ReadFile(path); err == nil {
		var stored []Session
		if json.Unmarshal(raw, &stored) == nil {
			s.sessions = stored
		}
	}
	return s
}

// Record appends a finished session and persists. Zero-length sessions
// with zero bytes (instant failures) are kept only if they lasted at
// least a second, so the history reflects real connections.
func (s *Store) Record(sess Session) {
	if sess.EndedUnix < sess.StartedUnix {
		sess.EndedUnix = sess.StartedUnix
	}
	if sess.UploadBytes < 0 {
		sess.UploadBytes = 0
	}
	if sess.DownloadBytes < 0 {
		sess.DownloadBytes = 0
	}
	if sess.EndedUnix-sess.StartedUnix < 1 && sess.UploadBytes == 0 && sess.DownloadBytes == 0 {
		return
	}
	s.mu.Lock()
	if sess.ID != "" {
		replaced := false
		for i, existing := range s.sessions {
			if existing.ID == sess.ID {
				s.sessions[i] = sess
				replaced = true
				break
			}
		}
		if replaced {
			s.saveLocked()
			s.mu.Unlock()
			return
		}
	}
	s.sessions = append(s.sessions, sess)
	if len(s.sessions) > MaxSessions {
		s.sessions = s.sessions[len(s.sessions)-MaxSessions:]
	}
	s.saveLocked()
	s.mu.Unlock()
}

// Sessions returns a copy, oldest first.
func (s *Store) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Session(nil), s.sessions...)
}

// DailyTotals aggregates the last `days` local calendar days ending
// today, oldest first. A session's bytes are attributed to the local
// day it started (sessions crossing midnight are rare and the chart
// stays simple and explainable). Days without sessions have
// HasData=false and zero bytes — never interpolated.
func (s *Store) DailyTotals(days int, now time.Time) []DayTotal {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	s.mu.Lock()
	sessions := append([]Session(nil), s.sessions...)
	s.mu.Unlock()

	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	byDate := map[string]*DayTotal{}
	out := make([]DayTotal, 0, days)
	for i := days - 1; i >= 0; i-- {
		d := today.AddDate(0, 0, -i)
		key := d.Format("2006-01-02")
		out = append(out, DayTotal{Date: key})
		byDate[key] = &out[len(out)-1]
	}
	for _, sess := range sessions {
		start := time.Unix(sess.StartedUnix, 0).In(loc)
		key := start.Format("2006-01-02")
		day, ok := byDate[key]
		if !ok {
			continue
		}
		day.UploadBytes += sess.UploadBytes
		day.DownloadBytes += sess.DownloadBytes
		day.Sessions++
		day.HasData = true
	}
	return out
}

// Summary builds the UI payload: daily chart data, recent sessions
// (newest first, capped) and totals. current* describes the live
// session, if any, and is added to today's bar by the caller only when
// it is real measured traffic.
func (s *Store) Summary(days, recent int, now time.Time) Summary {
	if recent <= 0 {
		recent = 20
	}
	sessions := s.Sessions()
	sum := Summary{Days: s.DailyTotals(days, now), TotalSessions: len(sessions)}
	for _, sess := range sessions {
		sum.TotalUpload += sess.UploadBytes
		sum.TotalDownload += sess.DownloadBytes
	}
	if n := len(sum.Days); n > 0 {
		sum.TodayUpload = sum.Days[n-1].UploadBytes
		sum.TodayDownload = sum.Days[n-1].DownloadBytes
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].StartedUnix > sessions[j].StartedUnix
	})
	if len(sessions) > recent {
		sessions = sessions[:recent]
	}
	sum.RecentSessions = sessions
	return sum
}

func (s *Store) saveLocked() {
	if s.path == "" {
		return
	}
	raw, err := json.Marshal(s.sessions)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Chmod(tmp, 0o600)
	_ = os.Rename(tmp, s.path)
}

// Clear wipes every recorded session from memory and disk (wave 2.4.0
// anonymous mode). The store stays usable afterwards.
func (s *Store) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.sessions = nil
	path := s.path
	s.mu.Unlock()
	if path != "" {
		_ = os.Remove(path)
		_ = os.Remove(path + ".tmp")
	}
}
