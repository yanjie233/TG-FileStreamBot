package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestBroadcastPreviewCancelConfirmAndDelivery(t *testing.T) {
	c := newChat(t)
	c.joined = true
	for id := int64(1); id <= 6; id++ {
		c.say(id, "/start", nil)
	}
	if err := c.db.changeRole(1, 3, "ban"); err != nil {
		t.Fatal(err)
	}
	if err := c.db.changeRole(1, 2, "promote"); err != nil {
		t.Fatal(err)
	}
	c.allowed = []int64{1, 2, 3, 4, 5}
	c.say(2, "/admin", nil)
	compose := c.findButton(t, "群发公告")
	c.click(2, compose)
	c.say(2, "旧公告", nil)
	old := c.findButton(t, "确认发送")
	c.click(2, "cancel")
	c.click(2, old)
	if !strings.Contains(c.last().Message, "失效") {
		t.Fatal("reused cancelled preview")
	}
	c.click(2, compose)
	c.say(2, "今晚维护\n请提前保存文件。", nil)
	confirm := c.findButton(t, "确认发送")
	if old == confirm || !strings.Contains(c.last().Message, "今晚维护") {
		t.Fatal("missing fresh preview")
	}
	c.click(1, confirm)
	c.click(2, old)
	for _, r := range c.sent {
		if strings.HasPrefix(r.Message, "📢 机器人公告") {
			t.Fatal("sent before confirmation")
		}
	}
	// Observe the real asynchronous path, including a user who left and a failed delivery.
	done := make(chan string, 1)
	var recipients []int64
	inv := c.api.Invoker()
	c.api = tg.NewClient(invokeFunc(func(in bin.Encoder, out bin.Decoder) error {
		switch r := in.(type) {
		case *tg.ChannelsGetParticipantRequest:
			if r.Participant.(*tg.InputPeerUser).UserID == 4 {
				return tgerr.New(400, "USER_NOT_PARTICIPANT")
			}
		case *tg.MessagesSendMessageRequest:
			id := r.Peer.(*tg.InputPeerUser).UserID
			if strings.HasPrefix(r.Message, "📢 机器人公告") {
				if !strings.Contains(r.Message, "今晚维护") {
					t.Error("wrong draft")
				}
				recipients = append(recipients, id)
				if id == 5 {
					return tgerr.New(403, "USER_IS_BLOCKED")
				}
			}
			if strings.Contains(r.Message, "群发完成") {
				done <- r.Message
				return nil
			}
		}
		return inv.Invoke(t.Context(), in, out)
	}))
	c.click(2, confirm)
	select {
	case summary := <-done:
		if !strings.Contains(summary, "成功 2") || !strings.Contains(summary, "失败 1") || !strings.Contains(summary, "跳过 3") {
			t.Fatal(summary)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no completion result")
	}
	c.click(2, confirm)
	if !strings.Contains(c.last().Message, "失效") {
		t.Fatal("accepted duplicate confirmation")
	}
	if len(recipients) != 3 || recipients[0] != 1 || recipients[1] != 2 || recipients[2] != 5 {
		t.Fatalf("wrong recipients %v", recipients)
	}
}
