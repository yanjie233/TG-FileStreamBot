package commands

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/celestix/gotgproto/dispatcher"
	"github.com/celestix/gotgproto/ext"
	"go.uber.org/zap"
)

func groupLabel(acc account, now time.Time) string {
	switch acc.group {
	case "admin":
		return "管理员"
	case "premium":
		days := int(math.Ceil(acc.until.Sub(now).Hours() / 24))
		return fmt.Sprintf("高级版（剩余 %d 天，到期 %s）", days, acc.until.Format("2006-01-02 15:04"))
	default:
		return "免费版"
	}
}

func (c *command) me(ctx context.Context, id int64) {
	c.dialog.set(id, adminStep{})
	now := time.Now()
	acc, err := c.db.account(id, now)
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	daily, weekly, err := c.db.usage(id, now)
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	dailyLimit, weeklyLimit, err := c.db.limits()
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	var out strings.Builder
	out.WriteString("👤 我的信息\n\n")
	fmt.Fprintf(&out, "用户组: %s\n", groupLabel(acc, now))
	if acc.group == "free" {
		fmt.Fprintf(&out, "📅 今日: %d/%d\n", daily, dailyLimit)
		fmt.Fprintf(&out, "📆 本周: %d/%d\n", weekly, weeklyLimit)
		left := min(dailyLimit-daily, weeklyLimit-weekly)
		if left < 0 {
			left = 0
		}
		fmt.Fprintf(&out, "📦 剩余可用: %d 个文件", left)
	} else {
		out.WriteString("📅 今日: 无限制\n📆 本周: 无限制\n📦 剩余可用: 无限制")
	}
	c.reply(ctx, id, out.String(), row(button("🎟 兑换码", "redeem")))
}

func (c *command) askRedeem(ctx context.Context, id int64) {
	c.dialog.set(id, adminStep{action: "redeem"})
	c.reply(ctx, id, "🎟 兑换高级版\n请输入 8 位兑换码（字母和数字），发送 /cancel 可取消。", row(button("取消", "cancel")))
}

// redeemInput consumes the pending code when the user is answering /me's redeem prompt.
func (c *command) redeemInput(ctx context.Context, id int64, text string) bool {
	step := c.dialog.peek(id)
	if step.action != "redeem" {
		return false
	}
	code := strings.ToUpper(strings.TrimSpace(text))
	if !validCDK(code) {
		c.dialog.set(id, step)
		c.reply(ctx, id, "兑换码应为 8 位字母和数字，请重新输入，或发送 /cancel 取消。")
		return true
	}
	days, until, err := c.db.redeemCDK(code, id, time.Now())
	switch {
	case errors.Is(err, errCDKInvalid):
		c.dialog.set(id, step)
		c.reply(ctx, id, "兑换码无效，请检查后重试，或发送 /cancel 取消。")
		return true
	case errors.Is(err, errCDKUsed):
		c.dialog.set(id, step)
		c.reply(ctx, id, "该兑换码已被使用，请更换其他兑换码。")
		return true
	case errors.Is(err, errDenied):
		c.dialog.set(id, adminStep{})
		c.reply(ctx, id, errDenied.Error())
		return true
	case err != nil:
		c.failed(ctx, id, err)
		return true
	}
	c.dialog.set(id, adminStep{})
	c.reply(ctx, id, fmt.Sprintf("✅ 兑换成功！已开通 %d 天高级版，有效期至 %s，期间无限制使用。",
		days, until.Format("2006-01-02 15:04")), row(button("👤 我的信息", "me")))
	return true
}

func (c *command) handleMedia(ctx *ext.Context, u *ext.Update, id int64) error {
	now := time.Now()
	acc, err := c.db.account(id, now)
	if err != nil {
		c.failed(ctx, id, err)
		return dispatcher.EndGroups
	}
	free := acc.group == "free"
	if free {
		daily, weekly, err := c.db.usage(id, now)
		if err != nil {
			c.failed(ctx, id, err)
			return dispatcher.EndGroups
		}
		dailyLimit, weeklyLimit, err := c.db.limits()
		if err != nil {
			c.failed(ctx, id, err)
			return dispatcher.EndGroups
		}
		var notice string
		if daily >= dailyLimit {
			notice = fmt.Sprintf("今日上传已达限额（%d/%d），请明天再试。", daily, dailyLimit)
		} else if weekly >= weeklyLimit {
			notice = fmt.Sprintf("本周上传已达限额（%d/%d），请下周再试。", weekly, weeklyLimit)
		}
		if notice != "" {
			c.reply(ctx, id, notice+"\n发送 /me 查看使用情况，或使用兑换码开通高级版解锁无限制。",
				row(button("👤 我的信息", "me"), button("🎟 兑换码", "redeem")))
			return dispatcher.EndGroups
		}
	}
	if sendLink(ctx, u, id) {
		if err := c.db.addAccepted(now); err != nil {
			c.log.Warn("记录今日接收文件数失败", zap.Error(err))
		}
		if free {
			if err := c.db.addUsage(id, now); err != nil {
				c.log.Warn("记录上传次数失败", zap.Error(err))
			}
		}
	}
	return dispatcher.EndGroups
}

func validAnnouncement(text string) bool {
	return text != "" && len(utf16.Encode([]rune(text))) <= 1000
}

func parseUserID(text string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || !validUserID(id) {
		return 0, false
	}
	return id, true
}
