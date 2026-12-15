package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
)

// Only unfinished steps live in memory. A restart cancels all pending input.
type adminStep struct {
	action  string
	confirm string
	text    string
	expires time.Time
}

type conversations struct {
	mu    sync.Mutex
	steps map[int64]adminStep
}

func (s *conversations) set(id int64, step adminStep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if step.action == "" {
		delete(s.steps, id)
		return
	}
	if s.steps == nil {
		s.steps = make(map[int64]adminStep)
	}
	step.expires = time.Now().Add(5 * time.Minute)
	s.steps[id] = step
}

func (s *conversations) peek(id int64) adminStep {
	s.mu.Lock()
	defer s.mu.Unlock()
	step := s.steps[id]
	if time.Now().After(step.expires) {
		delete(s.steps, id)
		return adminStep{}
	}
	return step
}

func (s *conversations) take(id int64, confirmation string) adminStep {
	s.mu.Lock()
	defer s.mu.Unlock()
	step := s.steps[id]
	if time.Now().After(step.expires) {
		delete(s.steps, id)
		return adminStep{}
	}
	if step.confirm != confirmation {
		return adminStep{}
	}
	delete(s.steps, id)
	return step
}

var roleActions = map[string]string{
	"ban": "加入黑名单", "unban": "移出黑名单", "promote": "添加管理员", "demote": "移除管理员",
}

var premiumLabels = map[int]string{7: "7 天", 15: "15 天", 30: "30 天（默认）"}

func premiumPicker(dataPrefix string) tg.KeyboardButtonRow {
	return row(
		button(premiumLabels[7], dataPrefix+":7"),
		button(premiumLabels[15], dataPrefix+":15"),
		button(premiumLabels[30], dataPrefix+":30"),
	)
}

func (c *command) panel(ctx context.Context, id int64, role string) {
	daily, weekly, err := c.db.limits()
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	rows := []tg.KeyboardButtonRow{
		row(button("🚫 加入黑名单", "ban"), button("移出黑名单", "unban")),
		row(button("查看黑名单", "banned:0"), button("查看管理员", "admin:0")),
	}
	if role == "owner" {
		rows = append(rows, row(button("添加管理员", "promote"), button("移除管理员", "demote")))
	}
	rows = append(rows,
		row(button("👑 高级版用户", "premium:0"), button("移除高级版", "revoke")),
		row(button("授予高级版", "grant"), button("🎟 生成 CDK", "cdk")),
		row(button(fmt.Sprintf("⚙️ 日限额: %d", daily), "daily"), button(fmt.Sprintf("⚙️ 周限额: %d", weekly), "weekly")),
		row(button("📝 修改公告", "notice"), button("📢 群发公告", "compose")),
	)
	c.reply(ctx, id, "🛠 管理面板\n选择一项操作。发送 /cancel 可取消输入。", rows...)
}

func (c *command) admin(ctx context.Context, id int64, role, action string) {
	if !isAdmin(role) || (role != "owner" && (action == "promote" || action == "demote")) {
		c.reply(ctx, id, "你没有权限执行此操作。")
		return
	}
	if strings.HasPrefix(action, "send:") {
		c.confirmBroadcast(ctx, id, action)
		return
	}
	c.dialog.set(id, adminStep{})
	switch {
	case action == "panel":
		c.panel(ctx, id, role)
	case action == "compose":
		c.dialog.set(id, adminStep{action: action})
		c.reply(ctx, id, "📢 公告模式\n请在 5 分钟内发送一条文字公告，预览并确认后才会群发。", row(button("取消", "cancel")))
	case action == "cancel":
		c.reply(ctx, id, "操作已取消。", row(button("返回管理面板", "panel")))
	case action == "cdk":
		c.reply(ctx, id, "🎟 生成 CDK\n请选择高级版有效期（默认 30 天）：",
			premiumPicker("cdk"), row(button("返回管理面板", "panel")))
	case strings.HasPrefix(action, "cdk:"):
		days, err := premiumDays(strings.TrimPrefix(action, "cdk:"))
		if err != nil {
			c.reply(ctx, id, "按钮已失效，请重新发送 /admin。")
			return
		}
		code, err := c.db.createCDK(id, days, time.Now())
		if err != nil {
			c.failed(ctx, id, err)
			return
		}
		c.reply(ctx, id, fmt.Sprintf("✅ 已生成 %d 天高级版 CDK：\n\n%s\n\n用户在 /me 中点击「兑换码」输入即可，一次性使用。", days, code),
			row(button("再生成一个", fmt.Sprintf("cdk:%d", days)), button("返回管理面板", "panel")))
	case action == "grant":
		c.reply(ctx, id, "👑 授予高级版\n请选择有效期（默认 30 天）：",
			premiumPicker("grant"), row(button("返回管理面板", "panel")))
	case strings.HasPrefix(action, "grant:"):
		days, err := premiumDays(strings.TrimPrefix(action, "grant:"))
		if err != nil {
			c.reply(ctx, id, "按钮已失效，请重新发送 /admin。")
			return
		}
		c.dialog.set(id, adminStep{action: fmt.Sprintf("grant:%d", days)})
		c.reply(ctx, id, fmt.Sprintf("👑 授予 %d 天高级版\n请在 5 分钟内发送目标用户的 Telegram 数字 ID。", days),
			row(button("取消", "cancel")))
	case action == "revoke":
		c.dialog.set(id, adminStep{action: action})
		c.reply(ctx, id, "移除高级版\n请在 5 分钟内发送目标用户的 Telegram 数字 ID。", row(button("取消", "cancel")))
	case action == "daily" || action == "weekly":
		c.dialog.set(id, adminStep{action: action})
		key, label, fallback := "daily_limit", "日限额", defaultDailyLimit
		if action == "weekly" {
			key, label, fallback = "weekly_limit", "周限额", defaultWeeklyLimit
		}
		value, _ := c.db.limit(key, fallback)
		c.reply(ctx, id, fmt.Sprintf("⚙️ 当前%s为 %d 个文件。\n请在 5 分钟内发送新的%s（正整数，仅对免费版生效）。", label, value, label),
			row(button("取消", "cancel")))
	case action == "notice":
		c.dialog.set(id, adminStep{action: action})
		text, err := c.db.announcement()
		if err != nil {
			c.failed(ctx, id, err)
			return
		}
		c.reply(ctx, id, "📝 修改公告\n当前 /start 公告：\n"+text+"\n\n请在 5 分钟内发送新的公告内容。", row(button("取消", "cancel")))
	case roleActions[action] != "":
		c.dialog.set(id, adminStep{action: action})
		c.reply(ctx, id, roleActions[action]+"\n请在 5 分钟内发送目标用户的 Telegram 数字 ID。", row(button("取消", "cancel")))
	default:
		kind, after, _ := strings.Cut(action, ":")
		cursor, err := strconv.ParseInt(after, 10, 64)
		if err != nil || cursor < 0 || (kind != "admin" && kind != "banned" && kind != "premium") {
			c.reply(ctx, id, "按钮已失效，请重新发送 /admin。")
			return
		}
		if kind == "premium" {
			c.showPremium(ctx, id, cursor)
			return
		}
		c.showList(ctx, id, kind, cursor)
	}
}

func (c *command) showList(ctx context.Context, id int64, kind string, cursor int64) {
	const size = 30
	ids, err := c.db.rolePage(kind, cursor, size+1)
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	title := "🚫 黑名单"
	if kind == "admin" {
		title = fmt.Sprintf("超级管理员 %d\n其他管理员", c.db.owner)
	}
	var out strings.Builder
	out.WriteString(title)
	if len(ids) == 0 {
		out.WriteString("\n暂无记录")
	}
	for _, uid := range ids[:min(size, len(ids))] {
		fmt.Fprintf(&out, "\n%d", uid)
	}
	buttons := row(button("返回管理面板", "panel"))
	if len(ids) > size {
		buttons.Buttons = append(buttons.Buttons, button("下一页", fmt.Sprintf("%s:%d", kind, ids[size-1])))
	}
	c.reply(ctx, id, out.String(), buttons)
}

func (c *command) showPremium(ctx context.Context, id int64, cursor int64) {
	const size = 30
	entries, err := c.db.premiumList(cursor, size+1, time.Now())
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	var out strings.Builder
	out.WriteString("👑 高级版用户")
	if len(entries) == 0 {
		out.WriteString("\n暂无记录")
	}
	for _, entry := range entries[:min(size, len(entries))] {
		fmt.Fprintf(&out, "\n%d  到期 %s", entry.ID, entry.Until.Format("2006-01-02 15:04"))
	}
	buttons := row(button("返回管理面板", "panel"))
	if len(entries) > size {
		buttons.Buttons = append(buttons.Buttons, button("下一页", fmt.Sprintf("premium:%d", entries[size-1].ID)))
	}
	c.reply(ctx, id, out.String(), buttons)
}

func (c *command) adminInput(ctx context.Context, id int64, text string) bool {
	step := c.dialog.peek(id)
	if step.action == "" || step.action == "redeem" {
		return false
	}
	step = c.dialog.take(id, "")
	text = strings.TrimSpace(text)
	switch {
	case step.action == "compose":
		c.previewBroadcast(ctx, id, text)
		return true
	case step.action == "daily" || step.action == "weekly":
		limit, err := strconv.Atoi(text)
		if err != nil || limit <= 0 || limit > maxLimit {
			c.dialog.set(id, step)
			c.reply(ctx, id, fmt.Sprintf("请发送 1 到 %d 之间的正整数，或发送 /cancel 取消。", maxLimit))
			return true
		}
		key, label := "daily_limit", "日限额"
		if step.action == "weekly" {
			key, label = "weekly_limit", "周限额"
		}
		if err := c.db.setLimit(key, limit); err != nil {
			c.failed(ctx, id, err)
			return true
		}
		c.reply(ctx, id, fmt.Sprintf("✅ %s已设置为 %d 个文件。", label, limit), row(button("返回管理面板", "panel")))
		return true
	case step.action == "notice":
		if !validAnnouncement(text) {
			c.dialog.set(id, step)
			c.reply(ctx, id, "公告不能为空，最多 1000 个字符。请重新输入，或发送 /cancel。")
			return true
		}
		if err := c.db.setAnnouncement(text); err != nil {
			c.failed(ctx, id, err)
			return true
		}
		c.reply(ctx, id, "✅ 公告已更新，/start 现在显示：\n\n"+c.startMessage(), row(button("返回管理面板", "panel")))
		return true
	case step.action == "revoke":
		target, ok := parseUserID(text)
		if !ok {
			c.dialog.set(id, step)
			c.reply(ctx, id, "请发送有效的 Telegram 数字用户 ID，或发送 /cancel 取消。")
			return true
		}
		if err := c.db.revokePremium(target); err != nil {
			c.reply(ctx, id, c.reportError(err))
			return true
		}
		c.reply(ctx, id, fmt.Sprintf("✅ 已移除用户 %d 的高级版。", target), row(button("返回管理面板", "panel")))
		return true
	case strings.HasPrefix(step.action, "grant:"):
		days, err := premiumDays(strings.TrimPrefix(step.action, "grant:"))
		if err != nil {
			c.reply(ctx, id, "按钮已失效，请重新发送 /admin。")
			return true
		}
		target, ok := parseUserID(text)
		if !ok {
			c.dialog.set(id, step)
			c.reply(ctx, id, "请发送有效的 Telegram 数字用户 ID，或发送 /cancel 取消。")
			return true
		}
		until, err := c.db.grantPremium(target, days, time.Now())
		if err != nil {
			c.reply(ctx, id, c.reportError(err))
			return true
		}
		c.reply(ctx, id, fmt.Sprintf("✅ 已为用户 %d 开通 %d 天高级版，有效期至 %s。",
			target, days, until.Format("2006-01-02 15:04")), row(button("返回管理面板", "panel")))
		return true
	}
	target, err := strconv.ParseInt(text, 10, 64)
	if err != nil || !constant.TDLibPeerID(target).IsUser() {
		c.dialog.set(id, step)
		c.reply(ctx, id, "请发送有效的 Telegram 数字用户 ID，或发送 /cancel 取消。")
		return true
	}
	if err = c.db.changeRole(id, target, step.action); err != nil {
		c.reply(ctx, id, c.reportError(err))
		return true
	}
	c.dialog.set(target, adminStep{})
	c.reply(ctx, id, fmt.Sprintf("✅ %s成功，用户 ID 为 %d。", roleActions[step.action], target), row(button("返回管理面板", "panel")))
	return true
}

func (c *command) reportError(err error) string {
	if errors.Is(err, errDenied) {
		return errDenied.Error()
	}
	c.log.Error("处理请求失败", zap.Error(err))
	return "暂时无法处理请求，请稍后重试。"
}
