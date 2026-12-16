package commands

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"EverythingSuckz/fsb/config"

	"github.com/shirou/gopsutil/v4/mem"
	"go.uber.org/zap"
)

func (c *command) about(ctx context.Context, id int64) {
	now := time.Now()
	active, total, err := c.db.stats(now)
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	dailyAccepted, err := c.db.dailyAccepted(now)
	if err != nil {
		c.failed(ctx, id, err)
		return
	}
	memory := "暂时无法读取"
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		const mb = 1024 * 1024
		memory = fmt.Sprintf("%d MB / %d MB", vm.Used/mb, vm.Total/mb)
	} else {
		c.log.Warn("读取服务器内存失败", zap.Error(err))
	}
	c.reply(ctx, id, fmt.Sprintf(`🤖 关于本机器人

📌 版本: %s

📊 服务器状态
  CPU 核心数: %d
  内存占用: %s
  Goroutine 数: %d

👥 用户统计
  近30天活跃: %d
  总使用人数: %d

📥 今日已接受 %d 个文件`, config.Version, runtime.NumCPU(), memory, runtime.NumGoroutine(), active, total, dailyAccepted))
}
