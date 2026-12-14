package commands

import (
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

func (c *chatTest) findButton(t *testing.T, label string) string {
	t.Helper()
	if kb, ok := c.last().ReplyMarkup.(*tg.ReplyInlineMarkup); ok {
		for _, r := range kb.Rows {
			for _, b := range r.Buttons {
				if btn, ok := b.(*tg.KeyboardButtonCallback); ok && strings.Contains(btn.Text, label) {
					return string(btn.Data)
				}
			}
		}
	}
	t.Fatalf("missing button %q in %s", label, c.last().Message)
	return ""
}

func TestAdminPanelWithRevocationAndLists(t *testing.T) {
	c := newChat(t)
	c.joined = true
	c.say(2, "/admin", nil)
	if !strings.Contains(c.last().Message, "权限") {
		t.Fatal("public panel")
	}
	c.say(1, "/admin", nil)
	promote := c.findButton(t, "添加管理员")
	c.click(1, promote)
	c.say(1, "not an ID", nil)
	if !strings.Contains(c.last().Message, "数字") {
		t.Fatal("invalid ID not rejected")
	}
	c.say(1, "2", nil)
	c.say(2, "/admin", nil)
	ban := c.findButton(t, "加入黑名单")
	c.click(2, promote)
	c.say(2, "4", nil)
	if r, _ := c.db.role(4); r != "" {
		t.Fatal("regular admin promoted another")
	}
	c.click(2, ban)
	c.say(2, "4", nil)
	if r, _ := c.db.role(4); r != "banned" {
		t.Fatal("ban failed")
	}
	c.say(2, "/admin", nil)
	c.click(2, c.findButton(t, "查看黑名单"))
	if !strings.Contains(c.last().Message, "4") {
		t.Fatal("missing ban list")
	}
	c.say(2, "/admin", nil)
	c.click(2, c.findButton(t, "移出黑名单"))
	c.say(2, "4", nil)
	if r, _ := c.db.role(4); r != "" {
		t.Fatal("unban failed")
	}
	c.click(2, ban)
	c.say(2, "/cancel", nil)
	c.say(2, "4", nil)
	if r, _ := c.db.role(4); r != "" {
		t.Fatal("cancel failed")
	}
	c.click(2, ban)
	c.say(1, "/admin", nil)
	c.click(1, c.findButton(t, "移除管理员"))
	c.say(1, "2", nil)
	c.say(2, "4", nil)
	c.click(2, ban)
	c.say(2, "4", nil)
	if r, _ := c.db.role(4); r != "" {
		t.Fatal("revocation failed")
	}
}
