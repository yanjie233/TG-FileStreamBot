package commands

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/constant"
)

const (
	defaultDailyLimit  = 50
	defaultWeeklyLimit = 500
	maxLimit           = 1000000
	cdkLength          = 8
	cdkAlphabet        = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

const defaultAnnouncement = "📢26.12.26:由于廉价的无限流量服务器的下线，目前找不到合适的廉价服务器，目前流量有限，为了保持更稳定的服务，现在加入日限额与周限额，目前定为50文件/日、500文件/周，如果后续还有更多的流量支持，可能会调整。"

var (
	errCDKInvalid = errors.New("兑换码无效")
	errCDKUsed    = errors.New("兑换码已被使用")
)

// User groups: free (default), premium (unlimited until a deadline), admin
// (owner or promoted admin, unlimited) and banned (blocked by the role table).
type account struct {
	group string
	until time.Time
}

func (s *store) account(id int64, now time.Time) (account, error) {
	role, err := s.role(id)
	if err != nil {
		return account{}, err
	}
	switch role {
	case "owner", "admin":
		return account{group: "admin"}, nil
	case "banned":
		return account{group: "banned"}, nil
	}
	var until int64
	err = s.QueryRow(`SELECT until FROM premium WHERE id=?`, id).Scan(&until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return account{}, err
	}
	if until > now.Unix() {
		return account{group: "premium", until: time.Unix(until, 0)}, nil
	}
	return account{group: "free"}, nil
}

func (s *store) setting(key string) (string, error) {
	return settingFrom(s.DB, key)
}

func settingFrom(q interface {
	QueryRow(string, ...any) *sql.Row
}, key string) (string, error) {
	var value string
	err := q.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (s *store) setSetting(key, value string) error {
	_, err := s.Exec(`INSERT INTO settings(key,value) VALUES(?,?)
        ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *store) limit(key string, fallback int) (int, error) {
	return limitFrom(s.DB, key, fallback)
}

func limitFrom(q interface {
	QueryRow(string, ...any) *sql.Row
}, key string, fallback int) (int, error) {
	raw, err := settingFrom(q, key)
	if err != nil || raw == "" {
		return fallback, err
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback, nil
	}
	return value, nil
}

func (s *store) limits() (daily, weekly int, err error) {
	if daily, err = s.limit("daily_limit", defaultDailyLimit); err != nil {
		return
	}
	weekly, err = s.limit("weekly_limit", defaultWeeklyLimit)
	return
}

func (s *store) setLimit(key string, value int) error {
	if (key != "daily_limit" && key != "weekly_limit") || value <= 0 || value > maxLimit {
		return errDenied
	}
	return s.setSetting(key, strconv.Itoa(value))
}

func (s *store) announcement() (string, error) {
	text, err := s.setting("announcement")
	if err != nil {
		return "", err
	}
	if text == "" {
		return defaultAnnouncement, nil
	}
	return text, nil
}

func (s *store) setAnnouncement(text string) error { return s.setSetting("announcement", text) }

func dayKey(t time.Time) string { return t.Local().Format("2006-01-02") }

// Weeks start on Monday 00:00 local time; the daily counter resets every day.
func weekStart(t time.Time) time.Time {
	local := t.Local()
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

func (s *store) usage(id int64, now time.Time) (daily, weekly int, err error) {
	return s.usageCounts(s.DB, id, now)
}

func (s *store) dailyAccepted(now time.Time) (int64, error) {
	var total int64
	err := s.QueryRow(`SELECT COALESCE(count,0) FROM accepted WHERE day=?`, dayKey(now)).Scan(&total)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return total, err
}

func (s *store) addAccepted(now time.Time) error {
	_, err := s.Exec(`INSERT INTO accepted(day,count) VALUES(?,1)
        ON CONFLICT(day) DO UPDATE SET count=count+1`, dayKey(now))
	return err
}

func (s *store) addUsage(id int64, now time.Time) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT INTO usage(id,day,count) VALUES(?,?,1)
        ON CONFLICT(id,day) DO UPDATE SET count=count+1`, id, dayKey(now)); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM usage WHERE id=? AND day<?`, id, dayKey(weekStart(now))); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) usageCounts(q interface {
	QueryRow(string, ...any) *sql.Row
}, id int64, now time.Time) (daily, weekly int, err error) {
	err = q.QueryRow(`SELECT
        COALESCE(SUM(CASE WHEN day=? THEN count ELSE 0 END),0), COALESCE(SUM(count),0)
        FROM usage WHERE id=? AND day>=?`, dayKey(now), id, dayKey(weekStart(now))).Scan(&daily, &weekly)
	return
}

func (s *store) reserveUsage(id int64, now time.Time) (bool, string, error) {
	tx, err := s.Begin()
	if err != nil {
		return false, "", err
	}
	defer tx.Rollback()

	daily, weekly, err := s.usageCounts(tx, id, now)
	if err != nil {
		return false, "", err
	}
	dailyLimit, err := limitFrom(tx, "daily_limit", defaultDailyLimit)
	if err != nil {
		return false, "", err
	}
	weeklyLimit, err := limitFrom(tx, "weekly_limit", defaultWeeklyLimit)
	if err != nil {
		return false, "", err
	}
	if daily >= dailyLimit {
		return false, fmt.Sprintf("今日上传已达限额（%d/%d），请明天再试。", daily, dailyLimit), nil
	}
	if weekly >= weeklyLimit {
		return false, fmt.Sprintf("本周上传已达限额（%d/%d），请下周再试。", weekly, weeklyLimit), nil
	}
	if _, err = tx.Exec(`INSERT INTO usage(id,day,count) VALUES(?,?,1)
        ON CONFLICT(id,day) DO UPDATE SET count=count+1`, id, dayKey(now)); err != nil {
		return false, "", err
	}
	if _, err = tx.Exec(`DELETE FROM usage WHERE id=? AND day<?`, id, dayKey(weekStart(now))); err != nil {
		return false, "", err
	}
	if err = tx.Commit(); err != nil {
		return false, "", err
	}
	return true, "", nil
}

func (s *store) commitUsage(id int64, now time.Time) error {
	_, err := s.Exec(`INSERT INTO usage(id,day,count) VALUES(?,?,1)
        ON CONFLICT(id,day) DO UPDATE SET count=count+1`, id, dayKey(now))
	return err
}

func (s *store) releaseUsage(id int64, now time.Time) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`UPDATE usage SET count=count-1 WHERE id=? AND day=? AND count>0`, id, dayKey(now)); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM usage WHERE id=? AND day=? AND count<=0`, id, dayKey(now)); err != nil {
		return err
	}
	return tx.Commit()
}

func premiumDays(raw string) (int, error) {
	days, err := strconv.Atoi(raw)
	if err != nil || (days != 7 && days != 15 && days != 30) {
		return 0, errDenied
	}
	return days, nil
}

func (s *store) extendPremium(tx *sql.Tx, target int64, days int, now time.Time) (time.Time, error) {
	base := now
	var existing int64
	err := tx.QueryRow(`SELECT until FROM premium WHERE id=?`, target).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, err
	}
	if existing > base.Unix() {
		base = time.Unix(existing, 0)
	}
	until := base.Add(time.Duration(days) * 24 * time.Hour)
	if _, err = tx.Exec(`INSERT INTO premium(id,until) VALUES(?,?)
        ON CONFLICT(id) DO UPDATE SET until=excluded.until`, target, until.Unix()); err != nil {
		return time.Time{}, err
	}
	return until, nil
}

func validUserID(target int64) bool {
	return target > 0 && constant.TDLibPeerID(target).IsUser()
}

func (s *store) grantPremium(target int64, days int, now time.Time) (time.Time, error) {
	if !validUserID(target) || days <= 0 {
		return time.Time{}, errDenied
	}
	tx, err := s.Begin()
	if err != nil {
		return time.Time{}, err
	}
	defer tx.Rollback()
	role, err := s.lookup(tx, target)
	if err != nil {
		return time.Time{}, err
	}
	if role == "banned" {
		return time.Time{}, errDenied
	}
	until, err := s.extendPremium(tx, target, days, now)
	if err != nil {
		return time.Time{}, err
	}
	return until, tx.Commit()
}

func (s *store) revokePremium(target int64) error {
	if !validUserID(target) {
		return errDenied
	}
	_, err := s.Exec(`DELETE FROM premium WHERE id=?`, target)
	return err
}

type premiumEntry struct {
	ID    int64
	Until time.Time
}

func (s *store) premiumList(after int64, limit int, now time.Time) ([]premiumEntry, error) {
	rows, err := s.Query(`SELECT id,until FROM premium WHERE until>? AND id>? ORDER BY id LIMIT ?`, now.Unix(), after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []premiumEntry
	for rows.Next() {
		var entry premiumEntry
		var until int64
		if err := rows.Scan(&entry.ID, &until); err != nil {
			return nil, err
		}
		entry.Until = time.Unix(until, 0)
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func newCDK() (string, error) {
	buf := make([]byte, cdkLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i, b := range buf {
		buf[i] = cdkAlphabet[int(b)%len(cdkAlphabet)]
	}
	return string(buf), nil
}

func validCDK(code string) bool {
	if len(code) != cdkLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !strings.ContainsRune(cdkAlphabet, rune(code[i])) {
			return false
		}
	}
	return true
}

func (s *store) createCDK(by int64, days int, now time.Time) (string, error) {
	if (days != 7 && days != 15 && days != 30) || !validUserID(by) {
		return "", errDenied
	}
	for range 8 {
		code, err := newCDK()
		if err != nil {
			return "", err
		}
		res, err := s.Exec(`INSERT OR IGNORE INTO cdk(code,days,created_by,created_at) VALUES(?,?,?,?)`,
			code, days, by, now.Unix())
		if err != nil {
			return "", err
		}
		if affected, err := res.RowsAffected(); err != nil {
			return "", err
		} else if affected == 1 {
			return code, nil
		}
	}
	return "", errors.New("生成兑换码失败，请重试")
}

// redeemCDK atomically consumes a code and extends the user's premium period.
func (s *store) redeemCDK(code string, id int64, now time.Time) (int, time.Time, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !validUserID(id) {
		return 0, time.Time{}, errDenied
	}
	tx, err := s.Begin()
	if err != nil {
		return 0, time.Time{}, err
	}
	defer tx.Rollback()
	var days int
	var usedBy sql.NullInt64
	err = tx.QueryRow(`SELECT days,used_by FROM cdk WHERE code=?`, code).Scan(&days, &usedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, errCDKInvalid
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	if usedBy.Valid {
		return 0, time.Time{}, errCDKUsed
	}
	role, err := s.lookup(tx, id)
	if err != nil {
		return 0, time.Time{}, err
	}
	if role == "banned" {
		return 0, time.Time{}, errDenied
	}
	res, err := tx.Exec(`UPDATE cdk SET used_by=?,used_at=? WHERE code=? AND used_by IS NULL`, id, now.Unix(), code)
	if err != nil {
		return 0, time.Time{}, err
	}
	if affected, err := res.RowsAffected(); err != nil {
		return 0, time.Time{}, err
	} else if affected != 1 {
		return 0, time.Time{}, errCDKUsed
	}
	until, err := s.extendPremium(tx, id, days, now)
	if err != nil {
		return 0, time.Time{}, err
	}
	if err = tx.Commit(); err != nil {
		return 0, time.Time{}, err
	}
	return days, until, nil
}
