package commands

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"EverythingSuckz/fsb/config"

	"github.com/celestix/gotgproto"
	"github.com/celestix/gotgproto/dispatcher"
	"github.com/celestix/gotgproto/dispatcher/handlers"
	"github.com/celestix/gotgproto/ext"
	"github.com/gotd/td/tg"
	"go.uber.org/zap"
)

type command struct {
	log          *zap.Logger
	db           *store
	api          *tg.Client
	channel      *tg.InputChannel
	joinURL      string
	allowed      []int64
	life         context.Context
	dialog       conversations
	broadcasting atomic.Bool
}

func Load(log *zap.Logger, client *gotgproto.Client) error {
	cfg := config.ValueOf
	life := client.CreateContext().Context
	ctx, cancel := context.WithTimeout(life, 20*time.Second)
	defer cancel()
	ch, err := resolveChannel(ctx, client.API(), cfg.ForceChannel, cfg.ForceChannelID)
	if err != nil {
		return fmt.Errorf("解析 FORCE_CHANNEL 失败: %w", err)
	}
	if err := checkStorageChannel(ch, cfg.LogChannelID); err != nil {
		return err
	}
	db, err := openStore(fmt.Sprintf("fsb-%d.db", client.Self.ID), cfg.AdminID)
	if err != nil {
		return fmt.Errorf("打开管理数据库失败: %w", err)
	}
	c := &command{log: log.Named("commands"), db: db, api: client.API(), channel: ch,
		joinURL: cfg.ForceChannelURL, allowed: cfg.AllowedUsers, life: life}
	context.AfterFunc(life, func() { db.Close() })
	client.Dispatcher.AddHandler(handlers.NewMessage(nil, c.message))
	client.Dispatcher.AddHandler(handlers.NewCallbackQuery(nil, c.callback))
	return nil
}

func (c *command) send(ctx context.Context, id int64, text string, markup tg.ReplyMarkupClass) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := c.api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer: &tg.InputPeerUser{UserID: id}, Message: text, ReplyMarkup: markup,
		NoWebpage: true, RandomID: rand.Int64(),
	})
	return err
}

func (c *command) reply(ctx context.Context, id int64, text string, rows ...tg.KeyboardButtonRow) {
	var markup tg.ReplyMarkupClass
	if len(rows) > 0 {
		markup = &tg.ReplyInlineMarkup{Rows: rows}
	}
	if err := c.send(ctx, id, text, markup); err != nil {
		c.log.Warn("发送回复失败", zap.Error(err))
	}
}

func row(buttons ...tg.KeyboardButtonClass) tg.KeyboardButtonRow {
	return tg.KeyboardButtonRow{Buttons: buttons}
}
func button(label, data string) *tg.KeyboardButtonCallback {
	return &tg.KeyboardButtonCallback{Text: label, Data: []byte(data)}
}

func (c *command) failed(ctx context.Context, id int64, err error) {
	c.log.Error("处理请求失败", zap.Error(err))
	c.reply(ctx, id, "暂时无法处理请求，请稍后重试。")
}

func (c *command) permitted(id int64, role string) bool {
	return role != "banned" && (len(c.allowed) == 0 || slices.Contains(c.allowed, id))
}

// All private messages and buttons go through the same gate before forwarding or counting.
func (c *command) authorize(ctx context.Context, id int64) (string, bool) {
	role, err := c.db.role(id)
	if err != nil {
		c.failed(ctx, id, err)
		return "", false
	}
	if !c.permitted(id, role) {
		c.reply(ctx, id, "你没有权限使用此机器人。")
		return "", false
	}
	joined, err := isMember(ctx, c.api, c.channel, id)
	if err != nil {
		c.log.Warn("频道验证失败，请检查机器人管理权限", zap.Error(err))
		c.reply(ctx, id, "暂时无法验证频道成员身份，请稍后重试或联系管理员。", row(button("重新验证", "check")))
		return "", false
	}
	if !joined {
		c.reply(ctx, id, "请先加入频道，再点击下方按钮验证。",
			row(&tg.KeyboardButtonURL{Text: "📢 加入频道", URL: c.joinURL}), row(button("✅ 我已加入，重新验证", "check")))
		return "", false
	}
	if err := c.db.touch(id, time.Now()); err != nil {
		c.failed(ctx, id, err)
		return "", false
	}
	return role, true
}

func (c *command) message(ctx *ext.Context, u *ext.Update) error {
	if _, ok := u.UpdateClass.(*tg.UpdateNewMessage); !ok {
		return dispatcher.EndGroups
	}
	msg := u.EffectiveMessage
	if msg == nil || msg.Message == nil || msg.Out || msg.IsService {
		return dispatcher.EndGroups
	}
	peer, ok := msg.PeerID.(*tg.PeerUser)
	if !ok || peer.UserID <= 0 || peer.UserID == ctx.Self.ID {
		return dispatcher.EndGroups
	}
	id := peer.UserID
	if msg.FromID != nil {
		from, ok := msg.FromID.(*tg.PeerUser)
		if !ok || from.UserID != id {
			return dispatcher.EndGroups
		}
	}
	role, ok := c.authorize(ctx, id)
	if !ok {
		return dispatcher.EndGroups
	}
	if supportedMedia(msg) {
		return c.handleMedia(ctx, u, id)
	}
	var name string
	_, forwarded := msg.GetFwdFrom()
	if fields := strings.Fields(msg.Text); len(fields) > 0 && !forwarded && strings.HasPrefix(fields[0], "/") {
		var suffix string
		name, suffix, _ = strings.Cut(strings.ToLower(fields[0]), "@")
		if suffix != "" && !strings.EqualFold(suffix, ctx.Self.Username) {
			return dispatcher.EndGroups
		}
	}
	switch name {
	case "/admin":
		c.admin(ctx, id, role, "panel")
	case "/cancel":
		c.dialog.set(id, adminStep{})
		if isAdmin(role) {
			c.reply(ctx, id, "操作已取消。", row(button("返回管理面板", "panel")))
		} else {
			c.reply(ctx, id, "操作已取消。")
		}
	case "/about":
		c.about(ctx, id)
	case "/me":
		c.me(ctx, id)
	case "/start":
		c.dialog.set(id, adminStep{})
		c.reply(ctx, id, c.startMessage())
	default:
		if !forwarded {
			if c.redeemInput(ctx, id, msg.Text) {
				return dispatcher.EndGroups
			}
			if isAdmin(role) && c.adminInput(ctx, id, msg.Text) {
				return dispatcher.EndGroups
			}
		}
		c.reply(ctx, id, "请发送文件，或使用 /start 查看帮助。")
	}
	return dispatcher.EndGroups
}

func (c *command) callback(ctx *ext.Context, u *ext.Update) error {
	q := u.CallbackQuery
	peer, ok := q.Peer.(*tg.PeerUser)
	if !ok || q.UserID <= 0 || q.UserID != peer.UserID {
		return dispatcher.EndGroups
	}
	if _, err := c.api.MessagesSetBotCallbackAnswer(ctx, &tg.MessagesSetBotCallbackAnswerRequest{QueryID: q.QueryID}); err != nil {
		c.log.Debug("应答按钮超时", zap.Error(err))
	}
	role, ok := c.authorize(ctx, q.UserID)
	if !ok {
		return dispatcher.EndGroups
	}
	data := string(q.Data)
	switch data {
	case "check":
		c.reply(ctx, q.UserID, "✅ 已通过频道验证。\n"+c.startMessage())
	case "cancel":
		c.dialog.set(q.UserID, adminStep{})
		if isAdmin(role) {
			c.reply(ctx, q.UserID, "操作已取消。", row(button("返回管理面板", "panel")))
		} else {
			c.reply(ctx, q.UserID, "操作已取消。")
		}
	case "me":
		c.me(ctx, q.UserID)
	case "redeem":
		c.askRedeem(ctx, q.UserID)
	default:
		c.admin(ctx, q.UserID, role, data)
	}
	return dispatcher.EndGroups
}
