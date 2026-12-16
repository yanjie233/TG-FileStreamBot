package commands

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuotaSettingsAndUsageWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")
	s := testStore(t, path)
	daily, weekly, err := s.limits()
	if err != nil || daily != 50 || weekly != 500 {
		t.Fatalf("default limits %d/%d %v", daily, weekly, err)
	}
	text, err := s.announcement()
	if err != nil || !strings.HasPrefix(text, "📢26.12.26:") {
		t.Fatalf("default announcement %q %v", text, err)
	}
	for _, tc := range []struct {
		key   string
		value int
		ok    bool
	}{
		{"daily_limit", 80, true}, {"weekly_limit", 1000, true},
		{"daily_limit", 0, false}, {"weekly_limit", -3, false}, {"daily_limit", maxLimit + 1, false},
		{"other", 5, false},
	} {
		if err := s.setLimit(tc.key, tc.value); (err == nil) != tc.ok {
			t.Fatalf("setLimit(%s,%d): %v", tc.key, tc.value, err)
		}
	}
	if err := s.setAnnouncement("新公告"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, path)
	if daily, weekly, _ = s.limits(); daily != 80 || weekly != 1000 {
		t.Fatalf("persisted limits %d/%d", daily, weekly)
	}
	if text, _ = s.announcement(); text != "新公告" {
		t.Fatalf("persisted announcement %q", text)
	}

	// 2026-12-16 is a Wednesday; the week starts on Monday 2026-12-14.
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	for _, at := range []time.Time{now, now, now, now.AddDate(0, 0, 1), now.AddDate(0, 0, 1)} {
		if err := s.addUsage(7, at); err != nil {
			t.Fatal(err)
		}
	}
	daily, weekly, err = s.usage(7, now.AddDate(0, 0, 1))
	if err != nil || daily != 2 || weekly != 5 {
		t.Fatalf("usage %d/%d %v", daily, weekly, err)
	}
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	daily, weekly, err = s.usage(7, monday)
	if err != nil || daily != 0 || weekly != 0 {
		t.Fatalf("week reset %d/%d %v", daily, weekly, err)
	}
	if err = s.addUsage(7, monday); err != nil {
		t.Fatal(err)
	}
	daily, weekly, _ = s.usage(7, monday)
	if daily != 1 || weekly != 1 {
		t.Fatalf("new week usage %d/%d", daily, weekly)
	}
}

func TestUsageReservationsEnforceLimitsAndReleaseFailures(t *testing.T) {
	s := testStore(t, filepath.Join(t.TempDir(), "users.db"))
	if err := s.setLimit("daily_limit", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.setLimit("weekly_limit", 3); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	for i := 0; i < 2; i++ {
		reserved, notice, err := s.reserveUsage(7, now)
		if err != nil || !reserved || notice != "" {
			t.Fatalf("reservation %d: reserved=%v notice=%q err=%v", i, reserved, notice, err)
		}
	}
	reserved, notice, err := s.reserveUsage(7, now)
	if err != nil || reserved || !strings.Contains(notice, "今日上传已达限额（2/2）") {
		t.Fatalf("daily limit: reserved=%v notice=%q err=%v", reserved, notice, err)
	}
	if err := s.releaseUsage(7, now); err != nil {
		t.Fatal(err)
	}
	if reserved, _, err = s.reserveUsage(7, now); err != nil || !reserved {
		t.Fatalf("released slot not reusable: reserved=%v err=%v", reserved, err)
	}
	if err := s.setLimit("daily_limit", 10); err != nil {
		t.Fatal(err)
	}
	if reserved, notice, err = s.reserveUsage(7, now.AddDate(0, 0, 1)); err != nil || !reserved {
		t.Fatalf("next day reservation: reserved=%v notice=%q err=%v", reserved, notice, err)
	}
	if reserved, notice, err = s.reserveUsage(7, now.AddDate(0, 0, 1)); err != nil || reserved || !strings.Contains(notice, "本周上传已达限额（3/3）") {
		t.Fatalf("weekly limit: reserved=%v notice=%q err=%v", reserved, notice, err)
	}
}

func TestConcurrentUsageReservationsCannotExceedLimit(t *testing.T) {
	s := testStore(t, filepath.Join(t.TempDir(), "users.db"))
	if err := s.setLimit("daily_limit", 10); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reserved, _, err := s.reserveUsage(7, now)
			if err != nil {
				t.Errorf("reserve: %v", err)
				return
			}
			if reserved {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := accepted.Load(); got != 10 {
		t.Fatalf("accepted %d concurrent reservations, want exactly 10", got)
	}
}

func TestGroupsPremiumAndCDK(t *testing.T) {
	s := testStore(t, filepath.Join(t.TempDir(), "users.db"))
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	acc, err := s.account(5, now)
	if err != nil || acc.group != "free" {
		t.Fatalf("default group %+v %v", acc, err)
	}
	if acc, _ = s.account(1, now); acc.group != "admin" {
		t.Fatalf("owner group %q", acc.group)
	}

	if _, err = s.grantPremium(5, 30, now); err != nil {
		t.Fatal(err)
	}
	acc, err = s.account(5, now)
	if err != nil || acc.group != "premium" || acc.until.Sub(now) != 30*24*time.Hour {
		t.Fatalf("premium %+v %v", acc, err)
	}
	if acc, _ = s.account(5, now.Add(31*24*time.Hour)); acc.group != "free" {
		t.Fatalf("expired premium still active: %+v", acc)
	}

	code, err := s.createCDK(1, 7, now)
	if err != nil || !validCDK(code) {
		t.Fatalf("cdk %q %v", code, err)
	}
	if _, err = s.createCDK(1, 10, now); err == nil {
		t.Fatal("unsupported duration accepted")
	}
	if _, _, err = s.redeemCDK("AAAAAAAA", 5, now); !errors.Is(err, errCDKInvalid) {
		t.Fatalf("unknown code: %v", err)
	}
	days, until, err := s.redeemCDK(strings.ToLower(code), 5, now)
	if err != nil || days != 7 {
		t.Fatalf("redeem %d %v %v", days, until, err)
	}
	if want := now.Add(37 * 24 * time.Hour); !until.Equal(want) {
		t.Fatalf("premium stacked to %v, want %v", until, want)
	}
	if _, _, err = s.redeemCDK(code, 6, now); !errors.Is(err, errCDKUsed) {
		t.Fatalf("reused code: %v", err)
	}
	if err = s.revokePremium(5); err != nil {
		t.Fatal(err)
	}
	if acc, _ = s.account(5, now); acc.group != "free" {
		t.Fatalf("revoke failed: %+v", acc)
	}

	if _, err = s.grantPremium(8, 15, now); err != nil {
		t.Fatal(err)
	}
	entries, err := s.premiumList(0, 10, now)
	if err != nil || len(entries) != 1 || entries[0].ID != 8 {
		t.Fatalf("premium list %+v %v", entries, err)
	}
	if err = s.changeRole(1, 9, "ban"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.grantPremium(9, 30, now); !errors.Is(err, errDenied) {
		t.Fatalf("banned granted premium: %v", err)
	}
}

func TestProDatabaseUpgradesInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pro.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, last_seen INTEGER NOT NULL);
        CREATE TABLE roles (id INTEGER PRIMARY KEY, role TEXT NOT NULL);
        INSERT INTO users(id,last_seen) VALUES(2,1700000000);
        INSERT INTO roles(id,role) VALUES(2,'admin')`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s := testStore(t, path)
	if daily, weekly, err := s.limits(); err != nil || daily != 50 || weekly != 500 {
		t.Fatalf("upgraded limits %d/%d %v", daily, weekly, err)
	}
	if role, err := s.role(2); err != nil || role != "admin" {
		t.Fatalf("existing role lost: %q %v", role, err)
	}
	if acc, err := s.account(3, time.Now()); err != nil || acc.group != "free" {
		t.Fatalf("new user group %+v %v", acc, err)
	}
	if _, err := s.createCDK(1, 30, time.Now()); err != nil {
		t.Fatalf("cdk table missing: %v", err)
	}
}
