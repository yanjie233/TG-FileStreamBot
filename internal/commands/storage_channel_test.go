package commands

import (
	"github.com/gotd/td/tg"
	"testing"
)

func TestDoNotInviteUsersToFileStorage(t *testing.T) {
	if err := checkStorageChannel(&tg.InputChannel{ChannelID: 77}, 77); err == nil {
		t.Fatal("bot would expose uploaded files in the required channel")
	}
	if err := checkStorageChannel(&tg.InputChannel{ChannelID: 78}, 77); err != nil {
		t.Fatal(err)
	}
}
