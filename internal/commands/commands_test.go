package commands

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/celestix/gotgproto/ext"
	"github.com/celestix/gotgproto/types"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"
)

type chatTest struct {
	*command
	ctx             *ext.Context
	joined          bool
	checkError      error
	checks, answers int
	sent            []*tg.MessagesSendMessageRequest
}

func newChat(t *testing.T) *chatTest {
	t.Helper()
	c := &chatTest{ctx: &ext.Context{Context: t.Context(), Self: &tg.User{ID: 1000, Username: "demo_bot"}}}
	api := tg.NewClient(invokeFunc(func(in bin.Encoder, out bin.Decoder) error {
		switch r := in.(type) {
		case *tg.ChannelsGetParticipantRequest:
			c.checks++
			if c.checkError != nil {
				return c.checkError
			}
			if !c.joined {
				return tgerr.New(400, "USER_NOT_PARTICIPANT")
			}
			out.(*tg.ChannelsChannelParticipant).Participant = &tg.ChannelParticipant{}
		case *tg.MessagesSetBotCallbackAnswerRequest:
			c.answers++
			out.(*tg.BoolBox).Bool = &tg.BoolTrue{}
		case *tg.MessagesSendMessageRequest:
			c.sent = append(c.sent, r)
			out.(*tg.UpdatesBox).Updates = &tg.Updates{}
		default:
			t.Fatalf("unexpected request %T", in)
		}
		return nil
	}))
	c.ctx.Raw = api
	c.command = &command{log: zap.NewNop(), db: testStore(t, filepath.Join(t.TempDir(), "db")), api: api,
		channel: &tg.InputChannel{ChannelID: 999}, joinURL: "https://t.me/my_news", life: t.Context()}
	return c
}

func (c *chatTest) say(id int64, text string, media tg.MessageMediaClass) {
	msg := &tg.Message{ID: 100, PeerID: &tg.PeerUser{UserID: id}, Message: text, Media: media}
	c.message(c.ctx, &ext.Update{UpdateClass: &tg.UpdateNewMessage{Message: msg}, EffectiveMessage: types.ConstructMessage(msg)})
}
func (c *chatTest) click(id int64, data string) {
	c.callback(c.ctx, &ext.Update{CallbackQuery: &tg.UpdateBotCallbackQuery{UserID: id, Peer: &tg.PeerUser{UserID: id}, Data: []byte(data)}})
}
func (c *chatTest) last() *tg.MessagesSendMessageRequest { return c.sent[len(c.sent)-1] }

func TestGateOnStartMediaRecheckAndLeave(t *testing.T) {
	c := newChat(t)
	c.say(2, "/start", nil)
	c.say(2, "", &tg.MessageMediaDocument{})
	if c.checks != 2 || len(c.sent) != 2 {
		t.Fatalf("checks %d replies %d", c.checks, len(c.sent))
	}
	markup := c.last().ReplyMarkup.(*tg.ReplyInlineMarkup)
	if markup.Rows[0].Buttons[0].(*tg.KeyboardButtonURL).URL != c.joinURL {
		t.Fatal("wrong invite")
	}
	_, total, err := c.db.stats(time.Now())
	if err != nil || total != 0 {
		t.Fatal("unverified user counted")
	}
	c.joined = true
	c.click(2, string(markup.Rows[1].Buttons[0].(*tg.KeyboardButtonCallback).Data))
	if c.answers != 1 || !strings.Contains(c.last().Message, "已通过") {
		t.Fatalf("recheck: %s", c.last().Message)
	}
	c.say(2, "/start payload", nil)
	if !strings.Contains(c.last().Message, "直链") {
		t.Fatal("start failed")
	}
	c.joined = false
	c.say(2, "", &tg.MessageMediaPhoto{})
	if !strings.Contains(c.last().Message, "加入频道") {
		t.Fatal("left member passed")
	}
	c.checkError = context.DeadlineExceeded
	c.say(3, "/start", nil)
	if !strings.Contains(c.last().Message, "暂时") {
		t.Fatal("verification error not reported")
	}
	active, total, err := c.db.stats(time.Now())
	if err != nil || total != 1 || active != 1 {
		t.Fatalf("stats %d/%d %v", active, total, err)
	}
}

func TestAccessBeforeCountingOrForwarding(t *testing.T) {
	c := newChat(t)
	c.joined = true
	c.allowed = []int64{2}
	if err := c.db.changeRole(1, 2, "ban"); err != nil {
		t.Fatal(err)
	}
	c.say(2, "/About", nil)
	c.say(3, "", &tg.MessageMediaPhoto{})
	c.click(2, "check")
	if c.checks != 0 || len(c.sent) != 3 {
		t.Fatal("access filter bypassed")
	}
	for _, peer := range []tg.PeerClass{&tg.PeerChat{ChatID: 2}, &tg.PeerChannel{ChannelID: 2}, &tg.PeerUser{UserID: 2}} {
		msg := &tg.Message{PeerID: peer, Out: true, Message: "/start"}
		c.message(c.ctx, &ext.Update{UpdateClass: &tg.UpdateNewMessage{Message: msg}, EffectiveMessage: types.ConstructMessage(msg)})
		msg.Out = false
		msg.FromID = &tg.PeerUser{UserID: 1}
		c.message(c.ctx, &ext.Update{UpdateClass: &tg.UpdateNewMessage{Message: msg}, EffectiveMessage: types.ConstructMessage(msg)})
	}
	if len(c.sent) != 3 {
		t.Fatal("responded to a group, outbound or mismatched message")
	}
	_, total, err := c.db.stats(time.Now())
	if err != nil || total != 0 {
		t.Fatal("unexpected stats")
	}
}
