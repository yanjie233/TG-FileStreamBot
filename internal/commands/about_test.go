package commands

import (
	"regexp"
	"testing"
	"time"
)

func TestAboutMatchesLayoutAndCounts(t *testing.T) {
	c := newChat(t)
	c.joined = true
	if err := c.db.touch(4, time.Now().Add(-31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := c.db.addAccepted(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := c.db.addAccepted(time.Now()); err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`^🤖 关于本机器人

📌 版本: 3\.2\.0-Ultra

📊 服务器状态
  CPU 核心数: [1-9][0-9]*
  内存占用: [0-9]+ MB / [1-9][0-9]* MB
  Goroutine 数: [1-9][0-9]*

👥 用户统计
  近30天活跃: 1
  总使用人数: 2

📥 今日已接受 2 个文件$`)
	for _, msg := range []string{"/About", "/about", "/ABOUT@demo_bot"} {
		c.say(3, msg, nil)
		if !want.MatchString(c.last().Message) {
			t.Fatalf("%s returned %s", msg, c.last().Message)
		}
	}
	t.Log(c.last().Message)
}
