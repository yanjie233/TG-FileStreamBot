package commands

import (
	"database/sql"
	"errors"
	"os"
	"strconv"
	"time"

	_ "github.com/glebarez/go-sqlite"
	"github.com/gotd/td/constant"
)

type store struct {
	*sql.DB
	owner int64
}

func openStore(path string, owner int64) (*store, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
        id INTEGER PRIMARY KEY, last_seen INTEGER NOT NULL
    );
    CREATE TABLE IF NOT EXISTS roles (
    id INTEGER PRIMARY KEY, role TEXT NOT NULL CHECK(role IN ('admin','banned'))
    );
    CREATE TABLE IF NOT EXISTS premium (
        id INTEGER PRIMARY KEY, until INTEGER NOT NULL
    );
    CREATE TABLE IF NOT EXISTS usage (
        id INTEGER NOT NULL, day TEXT NOT NULL, count INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(id, day)
    );
    CREATE TABLE IF NOT EXISTS accepted (
        day TEXT PRIMARY KEY, count INTEGER NOT NULL DEFAULT 0
    );
    CREATE TABLE IF NOT EXISTS settings (
        key TEXT PRIMARY KEY, value TEXT NOT NULL
    );
    CREATE TABLE IF NOT EXISTS cdk (
        code TEXT PRIMARY KEY, days INTEGER NOT NULL, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL,
        used_by INTEGER, used_at INTEGER
    )`); err != nil {
		db.Close()
		return nil, err
	}
	for key, value := range map[string]string{
		"daily_limit":  strconv.Itoa(defaultDailyLimit),
		"weekly_limit": strconv.Itoa(defaultWeeklyLimit),
		"announcement": defaultAnnouncement,
	} {
		if _, err = db.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, key, value); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &store{DB: db, owner: owner}, nil
}

func (s *store) touch(id int64, now time.Time) error {
	_, err := s.Exec(`INSERT INTO users(id,last_seen) VALUES(?,?) ON CONFLICT(id)
        DO UPDATE SET last_seen=max(users.last_seen,excluded.last_seen)`, id, now.Unix())
	return err
}

func (s *store) stats(now time.Time) (active, total int64, err error) {
	err = s.QueryRow(`SELECT COUNT(*) FILTER (WHERE last_seen >= ?),COUNT(*) FROM users`,
		now.Add(-30*24*time.Hour).Unix()).Scan(&active, &total)
	return
}

type roleReader interface {
	QueryRow(string, ...any) *sql.Row
}

func (s *store) role(id int64) (string, error) { return s.lookup(s.DB, id) }

func (s *store) lookup(q roleReader, id int64) (string, error) {
	if id == s.owner {
		return "owner", nil
	}
	var role string
	err := q.QueryRow(`SELECT role FROM roles WHERE id=?`, id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

func isAdmin(role string) bool { return role == "admin" || role == "owner" }

func (s *store) rolePage(kind string, after int64, limit int) ([]int64, error) {
	return s.ids(`SELECT id FROM roles WHERE role=? AND id>? AND id<>? ORDER BY id LIMIT ?`, kind, after, s.owner, limit)
}

func (s *store) ids(query string, args ...any) ([]int64, error) {
	rows, err := s.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

var errDenied = errors.New("权限不足或用户当前身份不允许这项操作。")

// Keep permission checks and writes in the same transaction, including for old menus.
func (s *store) changeRole(actor, target int64, action string) error {
	if !constant.TDLibPeerID(target).IsUser() || target == s.owner || target == actor {
		return errDenied
	}
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	by, err := s.lookup(tx, actor)
	if err != nil {
		return err
	}
	current, err := s.lookup(tx, target)
	if err != nil {
		return err
	}
	switch {
	case action == "promote" && by == "owner" && current == "":
		_, err = tx.Exec(`INSERT INTO roles(id,role) VALUES(?,'admin')`, target)
	case action == "ban" && isAdmin(by) && current == "":
		_, err = tx.Exec(`INSERT INTO roles(id,role) VALUES(?,'banned')`, target)
	case action == "unban" && isAdmin(by) && current == "banned",
		action == "demote" && by == "owner" && current == "admin":
		_, err = tx.Exec(`DELETE FROM roles WHERE id=?`, target)
	default:
		return errDenied
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
