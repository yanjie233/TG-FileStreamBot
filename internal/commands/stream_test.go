package commands

import (
	"strings"
	"testing"
	"time"

	"EverythingSuckz/fsb/config"
	"github.com/celestix/gotgproto/storage"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/tg"
)

func TestVerifiedUploadForwardsToStorageAndReturnsLink(t *testing.T) {
	c := newChat(t)
	cfg := config.ValueOf
	original := *cfg
	t.Cleanup(func() { *cfg = original })
	cfg.Host = "https://files.example.org"
	cfg.HashLength = 6
	cfg.LogChannelID = 77
	media := &tg.MessageMediaDocument{Document: &tg.Document{ID: 8, Size: 42, MimeType: "video/mp4", Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "a.mp4"}}}}
	inv := c.api.Invoker()
	var forwards int
	c.api = tg.NewClient(invokeFunc(func(in bin.Encoder, out bin.Decoder) error {
		if r, ok := in.(*tg.MessagesForwardMessagesRequest); ok {
			forwards++
			if r.ToPeer.(*tg.InputPeerChannel).ChannelID != 77 || r.FromPeer.(*tg.InputPeerUser).UserID != 2 || len(r.ID) != 1 || r.ID[0] != 100 {
				t.Fatal("unexpected forwarding target")
			}
			out.(*tg.UpdatesBox).Updates = &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: 55}, &tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 55, Media: media}}}}
			return nil
		}
		if r, ok := in.(*tg.MessagesSendMessageRequest); ok {
			c.sent = append(c.sent, r)
			out.(*tg.UpdatesBox).Updates = &tg.UpdateShortSentMessage{ID: 101}
			return nil
		}
		return inv.Invoke(t.Context(), in, out)
	}))
	c.ctx.PeerStorage = storage.NewPeerStorage(nil, true)
	c.ctx.PeerStorage.AddPeer(2, 12, storage.TypeUser, "")
	c.ctx.PeerStorage.AddPeer(77, 11, storage.TypeChannel, "")
	c.ctx.Raw = c.api
	c.ctx.Sender = message.NewSender(c.api)
	c.ctx.Entities = &tg.Entities{Users: map[int64]*tg.User{2: {ID: 2, AccessHash: 12}}}
	c.say(2, "", media)
	if forwards != 0 {
		t.Fatal("unverified upload forwarded")
	}
	c.joined = true
	c.say(2, "", media)
	if forwards != 1 || !strings.HasPrefix(c.last().Message, "https://files.example.org/stream/55?hash=") {
		t.Fatalf("forwards %d, reply %s", forwards, c.last().Message)
	}
	if len(c.last().ReplyMarkup.(*tg.ReplyInlineMarkup).Rows[0].Buttons) != 2 {
		t.Fatal("missing download or play button")
	}
	if daily, weekly, err := c.db.usage(2, time.Now()); err != nil || daily != 1 || weekly != 1 {
		t.Fatalf("upload not counted: %d/%d %v", daily, weekly, err)
	}
}
