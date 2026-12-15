package commands

import "go.uber.org/zap"

const greeting = "你好，欢迎使用TGFileBot，你可以将文件、图片、表情等发送给我，我将返回一个直链给你。"

func startText(announcement string) string {
	if announcement == "" {
		return greeting
	}
	return greeting + " " + announcement
}

func (c *command) startMessage() string {
	announcement, err := c.db.announcement()
	if err != nil {
		c.log.Warn("读取公告失败", zap.Error(err))
		announcement = defaultAnnouncement
	}
	return startText(announcement)
}
