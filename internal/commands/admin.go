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
		rows := []tg.KeyboardButtonRow{
			row(button("🚫 加入黑名单", "ban"), button("移出黑名单", "unban")),
			row(button("查看黑名单", "banned:0"), button("查看管理员", "admin:0")),
		}
		if role == "owner" {
			rows = append(rows, row(button("添加管理员", "promote"), button("移除管理员", "demote")))
		}
		rows = append(rows, row(button("📢 群发公告", "compose")))
		c.reply(ctx, id, "🛠 管理面板\n选择一项操作。发送 /cancel 可取消输入。", rows...)
	case action == "compose":
		c.dialog.set(id, adminStep{action: action})
		c.reply(ctx, id, "📢 公告模式\n请在 5 分钟内发送一条文字公告，预览并确认后才会群发。", row(button("取消", "cancel")))
	case action == "cancel":
		c.reply(ctx, id, "操作已取消。", row(button("返回管理面板", "panel")))
	case roleActions[action] != "":
		c.dialog.set(id, adminStep{action: action})
		c.reply(ctx, id, roleActions[action]+"\n请在 5 分钟内发送目标用户的 Telegram 数字 ID。", row(button("取消", "cancel")))
	default:
		kind, after, _ := strings.Cut(action, ":")
		cursor, err := strconv.ParseInt(after, 10, 64)
		if err != nil || cursor < 0 || (kind != "admin" && kind != "banned") {
			c.reply(ctx, id, "按钮已失效，请重新发送 /admin。")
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

func (c *command) adminInput(ctx context.Context, id int64, text string) bool {
	step := c.dialog.take(id, "")
	if step.action == "" {
		return false
	}
	if step.action == "compose" {
		c.previewBroadcast(ctx, id, strings.TrimSpace(text))
		return true
	}
	target, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || !constant.TDLibPeerID(target).IsUser() {
		c.dialog.set(id, step)
		c.reply(ctx, id, "请发送有效的 Telegram 数字用户 ID，或发送 /cancel 取消。")
		return true
	}
	if err = c.db.changeRole(id, target, step.action); err != nil {
		if errors.Is(err, errDenied) {
			c.reply(ctx, id, errDenied.Error())
		} else {
			c.failed(ctx, id, err)
		}
		return true
	}
	c.dialog.set(target, adminStep{})
	c.reply(ctx, id, fmt.Sprintf("✅ %s成功，用户 ID 为 %d。", roleActions[step.action], target), row(button("返回管理面板", "panel")))
	return true
}
