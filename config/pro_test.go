package config

import (
	"testing"

	"github.com/kelseyhightower/envconfig"
)

func TestProSettings(t *testing.T) {
	for _, tc := range []struct {
		owner, channel, link string
		wantID               int64
		wantURL              string
	}{
		{"12345678901", "@my_news", "", 0, "https://t.me/my_news"},
		{"42", "-1001234567890", "https://t.me/+abcXYZ_2-", 1234567890, "https://t.me/+abcXYZ_2-"},
		{"0", "@my_news", "", 0, ""}, {"-4", "@my_news", "", 0, ""},
		{"", "@my_news", "", 0, ""}, {"42", "", "", 0, ""},
		{"42", "@bad news", "", 0, ""}, {"42", "-1001234567890", "", 0, ""},
		{"42", "-42", "https://t.me/+private", 0, ""},
		{"42", "-1001234567890", "https://t.me.evil.example/+invite", 0, ""},
	} {
		t.Run(tc.owner+"_"+tc.channel, func(t *testing.T) {
			for k, v := range map[string]string{"API_ID": "1", "API_HASH": "x", "BOT_TOKEN": "x", "LOG_CHANNEL": "-1001111111111", "ADMIN_ID": tc.owner, "FORCE_CHANNEL": tc.channel, "FORCE_CHANNEL_URL": tc.link} {
				t.Setenv(k, v)
			}
			var cfg config
			err := envconfig.Process("", &cfg)
			if err == nil {
				err = cfg.validatePro()
			}
			if tc.wantURL == "" {
				if err == nil {
					t.Error("accepted invalid settings")
				}
				return
			}
			if err != nil || cfg.ForceChannelID != tc.wantID || cfg.ForceChannelURL != tc.wantURL || cfg.AdminID <= 0 {
				t.Fatalf("unexpected settings: %v, %d, %q", err, cfg.ForceChannelID, cfg.ForceChannelURL)
			}
		})
	}
}

func TestStorageChannelID(t *testing.T) {
	for in, want := range map[int64]int64{-1001234567890: 1234567890, 1001234567890: 1234567890, 2110034567: 2110034567, -1002110034567: 2110034567, 1001234567: 1001234567} {
		if got := storageChannelID(in); got != want {
			t.Errorf("storage channel %d became %d, want %d", in, got, want)
		}
	}
}
