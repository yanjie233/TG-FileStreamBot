package commands

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/tgerr"
	"golang.org/x/time/rate"
)

func (c *command) previewBroadcast(ctx context.Context, id int64, text string) {
	if text == "" || len(utf16.Encode([]rune(text))) > 3800 {
		c.dialog.set(id, adminStep{action: "compose"})
		c.reply(ctx, id, "公告不能为空，最多 3800 个 UTF-16 单位。请重新输入，或发送 /cancel。")
		return
	}
	message := "📢 机器人公告\n\n" + text
	confirmation := "send:" + rand.Text()
	c.dialog.set(id, adminStep{action: "confirm", text: message, confirm: confirmation})
	c.reply(ctx, id, "公告预览 · 确认后发送给使用过机器人且仍在频道的用户（含管理员）。\n\n"+message,
		row(button("✅ 确认发送", confirmation), button("取消", "cancel")))
}

func (c *command) confirmBroadcast(ctx context.Context, id int64, confirmation string) {
	step := c.dialog.take(id, confirmation)
	if step.action != "confirm" {
		c.reply(ctx, id, "公告已失效或已发送，请重新打开 /admin。")
		return
	}
	if !c.broadcasting.CompareAndSwap(false, true) {
		c.reply(ctx, id, "已有公告正在发送，请等它完成后重新创建公告。")
		return
	}
	c.reply(ctx, id, "已开始群发，结束时会通知你发送结果。")
	go func() {
		defer c.broadcasting.Store(false)
		c.broadcast(c.life, id, step.text)
	}()
}

// Release the SQLite connection before waiting on Telegram. The audience is a
// snapshot, but permissions and channel membership are checked at delivery.
func (c *command) broadcast(ctx context.Context, actor int64, message string) {
	ids, err := c.db.ids(`SELECT id FROM users ORDER BY id`)
	if err != nil {
		c.failed(ctx, actor, err)
		return
	}
	limiter := rate.NewLimiter(rate.Every(150*time.Millisecond), 1)
	var sent, failed, skipped int
	status := "群发完成"
	for _, id := range ids {
		if err := limiter.Wait(ctx); err != nil {
			return
		}
		role, err := c.db.role(actor)
		if err != nil || !isAdmin(role) {
			status = "群发中止，无法确认管理员权限"
			break
		}
		role, err = c.db.role(id)
		if err != nil {
			status = "群发中止，无法读取名单"
			break
		}
		if !c.permitted(id, role) {
			skipped++
			continue
		}
		joined, err := isMember(ctx, c.api, c.channel, id)
		if err == nil && !joined {
			skipped++
			continue
		}
		if err == nil {
			err = c.send(ctx, id, message, nil)
		}
		if err == nil {
			sent++
			continue
		}
		failed++
		if wait, ok := tgerr.AsFloodWait(err); ok {
			status = fmt.Sprintf("Telegram 限流，群发中止。请等待 %s 后再操作", wait)
			break
		}
	}
	c.reply(ctx, actor, fmt.Sprintf("%s\n成功 %d · 失败 %d · 跳过 %d · 未处理 %d", status, sent, failed, skipped, len(ids)-sent-failed-skipped))
}
