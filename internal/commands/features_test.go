package commands

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

var cdkPattern = regexp.MustCompile(`[A-HJ-NP-Z2-9]{8}`)

func TestMeRedeemFlowAndQuota(t *testing.T) {
	c := newChat(t)
	c.joined = true

	c.say(2, "/me", nil)
	msg := c.last().Message
	for _, want := range []string{"用户组: 免费版", "📅 今日: 0/50", "📆 本周: 0/500", "📦 剩余可用: 50 个文件"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("/me missing %q: %s", want, msg)
		}
	}
	redeem := c.findButton(t, "兑换码")
	c.click(2, redeem)
	if !strings.Contains(c.last().Message, "8 位兑换码") {
		t.Fatalf("redeem prompt: %s", c.last().Message)
	}
	c.say(2, "bad", nil)
	if !strings.Contains(c.last().Message, "8 位字母和数字") {
		t.Fatalf("invalid code accepted: %s", c.last().Message)
	}
	c.say(2, "AAAAAAAA", nil)
	if !strings.Contains(c.last().Message, "兑换码无效") {
		t.Fatalf("unknown code: %s", c.last().Message)
	}

	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "生成 CDK"))
	for _, want := range []string{"7 天", "15 天", "30 天（默认）"} {
		c.findButton(t, want)
	}
	c.click(1, c.findButton(t, "7 天"))
	code := cdkPattern.FindString(c.last().Message)
	if !validCDK(code) || !strings.Contains(c.last().Message, "7 天高级版 CDK") {
		t.Fatalf("cdk not generated: %s", c.last().Message)
	}

	c.say(2, "/me", nil)
	c.click(2, c.findButton(t, "兑换码"))
	c.say(2, code, nil)
	if !strings.Contains(c.last().Message, "兑换成功") || !strings.Contains(c.last().Message, "7 天高级版") {
		t.Fatalf("redeem failed: %s", c.last().Message)
	}
	c.say(2, "/me", nil)
	msg = c.last().Message
	if !strings.Contains(msg, "用户组: 高级版") || !strings.Contains(msg, "📅 今日: 无限制") || !strings.Contains(msg, "剩余可用: 无限制") {
		t.Fatalf("premium /me: %s", msg)
	}

	// The same CDK cannot be redeemed again.
	c.say(3, "/me", nil)
	c.click(3, c.findButton(t, "兑换码"))
	c.say(3, code, nil)
	if !strings.Contains(c.last().Message, "已被使用") {
		t.Fatalf("reused cdk: %s", c.last().Message)
	}

	// Free users are blocked after reaching the daily or weekly limit.
	if err := c.db.setLimit("daily_limit", 1); err != nil {
		t.Fatal(err)
	}
	if err := c.db.addUsage(4, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.say(4, "", &tg.MessageMediaPhoto{})
	if !strings.Contains(c.last().Message, "今日上传已达限额（1/1）") {
		t.Fatalf("daily quota: %s", c.last().Message)
	}
	if err := c.db.setLimit("daily_limit", 100); err != nil {
		t.Fatal(err)
	}
	if err := c.db.setLimit("weekly_limit", 1); err != nil {
		t.Fatal(err)
	}
	if err := c.db.addUsage(5, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.say(5, "", &tg.MessageMediaPhoto{})
	if !strings.Contains(c.last().Message, "本周上传已达限额（1/1）") {
		t.Fatalf("weekly quota: %s", c.last().Message)
	}
}

func TestAdminLimitsAnnouncementAndPremium(t *testing.T) {
	c := newChat(t)
	c.joined = true

	c.say(1, "/admin", nil)
	if !strings.Contains(c.last().Message, "管理面板") {
		t.Fatalf("panel: %s", c.last().Message)
	}
	c.findButton(t, "日限额: 50")
	c.findButton(t, "周限额: 500")
	c.click(1, c.findButton(t, "日限额: 50"))
	c.say(1, "abc", nil)
	if !strings.Contains(c.last().Message, "正整数") {
		t.Fatalf("invalid limit accepted: %s", c.last().Message)
	}
	c.say(1, "80", nil)
	if !strings.Contains(c.last().Message, "日限额已设置为 80") {
		t.Fatalf("daily limit: %s", c.last().Message)
	}
	if daily, _, _ := c.db.limits(); daily != 80 {
		t.Fatalf("daily limit stored %d", daily)
	}
	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "周限额: 500"))
	c.say(1, "800", nil)
	if _, weekly, _ := c.db.limits(); weekly != 800 {
		t.Fatalf("weekly limit stored %d", weekly)
	}

	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "修改公告"))
	c.say(1, "测试公告内容", nil)
	if !strings.Contains(c.last().Message, "公告已更新") {
		t.Fatalf("announcement update: %s", c.last().Message)
	}
	c.say(2, "/start", nil)
	if !strings.Contains(c.last().Message, "欢迎使用TGFileBot") || !strings.Contains(c.last().Message, "测试公告内容") {
		t.Fatalf("start not updated: %s", c.last().Message)
	}

	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "授予高级版"))
	c.click(1, c.findButton(t, "15 天"))
	c.say(1, "2", nil)
	if !strings.Contains(c.last().Message, "15 天高级版") {
		t.Fatalf("grant: %s", c.last().Message)
	}
	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "高级版用户"))
	if !strings.Contains(c.last().Message, "2  到期") {
		t.Fatalf("premium list: %s", c.last().Message)
	}
	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "移除高级版"))
	c.say(1, "2", nil)
	if !strings.Contains(c.last().Message, "已移除用户 2 的高级版") {
		t.Fatalf("revoke: %s", c.last().Message)
	}
	c.say(2, "/me", nil)
	if !strings.Contains(c.last().Message, "用户组: 免费版") {
		t.Fatalf("still premium: %s", c.last().Message)
	}
}

func TestDefaultStartTextMatchesRequestedCopy(t *testing.T) {
	const want = "你好，欢迎使用TGFileBot，你可以将文件、图片、表情等发送给我，我将返回一个直链给你。 📢26.12.26:由于廉价的无限流量服务器的下线，目前找不到合适的廉价服务器，目前流量有限，为了保持更稳定的服务，现在加入日限额与周限额，目前定为50文件/日、500文件/周，如果后续还有更多的流量支持，可能会调整。"
	if got := startText(defaultAnnouncement); got != want {
		t.Fatalf("start text\n got: %s\nwant: %s", got, want)
	}
}
