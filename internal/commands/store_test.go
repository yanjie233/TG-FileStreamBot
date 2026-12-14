package commands

import (
	"path/filepath"
	"testing"
	"time"
)

func testStore(t *testing.T, path string) *store {
	t.Helper()
	db, err := openStore(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestDistinctUsersAndRollingActivitySurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")
	s := testStore(t, path)
	now := time.Unix(1900000000, 0)
	for _, visit := range []struct {
		id  int64
		age time.Duration
	}{
		{1, 31 * 24 * time.Hour}, {1, 0}, {1, 35 * 24 * time.Hour},
		{2, 30 * 24 * time.Hour}, {3, 30*24*time.Hour + time.Second},
	} {
		if err := s.touch(visit.id, now.Add(-visit.age)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, path)
	active, total, err := s.stats(now)
	if err != nil || active != 2 || total != 3 {
		t.Fatalf("active=%d total=%d err=%v", active, total, err)
	}
}

func TestRolePermissionsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")
	s := testStore(t, path)
	for _, tc := range []struct {
		actor, target int64
		action        string
		ok            bool
	}{
		{3, 2, "promote", false}, {1, 2, "promote", true}, {2, 3, "promote", false},
		{2, 1, "ban", false}, {1, 2, "ban", false}, {2, 3, "ban", true}, {1, 3, "promote", false},
		{2, 1, "demote", false}, {1, 1, "demote", false}, {1, -5, "ban", false},
		{1, 3, "demote", false}, {1, 2, "unban", false},
	} {
		if err := s.changeRole(tc.actor, tc.target, tc.action); (err == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testStore(t, path)
	for id, want := range map[int64]string{1: "owner", 2: "admin", 3: "banned", 4: ""} {
		got, err := s.role(id)
		if err != nil || got != want {
			t.Fatalf("role(%d) = %q %v", id, got, err)
		}
	}
	if err := s.changeRole(2, 3, "unban"); err != nil {
		t.Fatal(err)
	}
	if err := s.changeRole(1, 2, "demote"); err != nil {
		t.Fatal(err)
	}
	if err := s.changeRole(2, 3, "ban"); err == nil {
		t.Fatal("revoked admin could still ban")
	}
	_, total, err := s.stats(time.Now())
	if err != nil || total != 0 {
		t.Fatalf("changing roles must not create users: %d %v", total, err)
	}
}
