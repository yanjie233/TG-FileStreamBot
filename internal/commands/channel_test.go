package commands

import (
	"context"
	"errors"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// Exercise the generated Telegram client offline, replacing only the network transport.
type invokeFunc func(bin.Encoder, bin.Decoder) error

func (f invokeFunc) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(in, out)
}

func TestResolvePublicAndPrivateChannel(t *testing.T) {
	for _, id := range []int64{0, 9999} {
		api := tg.NewClient(invokeFunc(func(in bin.Encoder, out bin.Decoder) error {
			channel := &tg.Channel{ID: 9999, Broadcast: true}
			channel.SetAccessHash(57)
			switch r := in.(type) {
			case *tg.ContactsResolveUsernameRequest:
				if r.Username != "demo_channel" || id != 0 {
					t.Fatal("unexpected username")
				}
				v := out.(*tg.ContactsResolvedPeer)
				v.Peer = &tg.PeerChannel{ChannelID: 9999}
				v.Chats = []tg.ChatClass{channel}
			case *tg.ChannelsGetChannelsRequest:
				if r.ID[0].(*tg.InputChannel).ChannelID != id || id == 0 {
					t.Fatal("unexpected channel")
				}
				out.(*tg.MessagesChatsBox).Chats = &tg.MessagesChats{Chats: []tg.ChatClass{channel}}
			default:
				t.Fatalf("unexpected RPC %T", r)
			}
			return nil
		}))
		got, err := resolveChannel(t.Context(), api, "@demo_channel", id)
		if err != nil || got.ChannelID != 9999 || got.AccessHash != 57 {
			t.Fatalf("resolve: %+v %v", got, err)
		}
	}
}

func TestChannelMembershipFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		member   tg.ChannelParticipantClass
		rpcErr   error
		ok, fail bool
	}{
		{&tg.ChannelParticipant{}, nil, true, false}, {&tg.ChannelParticipantAdmin{}, nil, true, false},
		{&tg.ChannelParticipantCreator{}, nil, true, false}, {&tg.ChannelParticipantSelf{}, nil, true, false},
		{&tg.ChannelParticipantBanned{}, nil, false, false}, {&tg.ChannelParticipantLeft{}, nil, false, false},
		{nil, tgerr.New(400, "USER_NOT_PARTICIPANT"), false, false},
		{nil, tgerr.New(403, "CHAT_ADMIN_REQUIRED"), false, true}, {nil, errors.New("offline"), false, true},
	} {
		api := tg.NewClient(invokeFunc(func(in bin.Encoder, out bin.Decoder) error {
			r := in.(*tg.ChannelsGetParticipantRequest)
			if r.Channel.(*tg.InputChannel).ChannelID != 9999 || r.Participant.(*tg.InputPeerUser).UserID != 42 {
				t.Fatal("wrong peer")
			}
			out.(*tg.ChannelsChannelParticipant).Participant = tc.member
			return tc.rpcErr
		}))
		got, err := isMember(t.Context(), api, &tg.InputChannel{ChannelID: 9999}, 42)
		if got != tc.ok || (err != nil) != tc.fail {
			t.Fatalf("%T %v: got %v, %v", tc.member, tc.rpcErr, got, err)
		}
	}
}
