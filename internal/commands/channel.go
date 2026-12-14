package commands

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

// Resolve once at startup. Only the channel identity is cached, never membership.
func resolveChannel(ctx context.Context, api *tg.Client, name string, id int64) (*tg.InputChannel, error) {
	var chats []tg.ChatClass
	if id == 0 {
		result, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(name, "@")})
		if err != nil {
			return nil, err
		}
		peer, ok := result.Peer.(*tg.PeerChannel)
		if !ok {
			return nil, errors.New("FORCE_CHANNEL 不是频道")
		}
		id = peer.ChannelID
		chats = result.Chats
	} else {
		result, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{&tg.InputChannel{ChannelID: id}})
		if err != nil {
			return nil, err
		}
		chats = result.GetChats()
	}
	for _, chat := range chats {
		if ch, ok := chat.(*tg.Channel); ok && ch.ID == id && ch.Broadcast {
			return ch.AsInput(), nil
		}
	}
	return nil, errors.New("无法访问 FORCE_CHANNEL，请确认频道信息和机器人管理权限")
}

func checkStorageChannel(ch *tg.InputChannel, storageID int64) error {
	if ch.ChannelID == storageID {
		return errors.New("FORCE_CHANNEL 不能与存放用户文件的 LOG_CHANNEL 相同，请使用独立频道")
	}
	return nil
}

func isMember(ctx context.Context, api *tg.Client, ch *tg.InputChannel, userID int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// A bot can use a zero access hash for a peer it has interacted with.
	result, err := api.ChannelsGetParticipant(ctx, &tg.ChannelsGetParticipantRequest{
		Channel: ch, Participant: &tg.InputPeerUser{UserID: userID},
	})
	if tg.IsUserNotParticipant(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch result.Participant.(type) {
	case *tg.ChannelParticipant, *tg.ChannelParticipantAdmin, *tg.ChannelParticipantCreator, *tg.ChannelParticipantSelf:
		return true, nil
	default:
		return false, nil
	}
}
