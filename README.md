> [!TIP]
> 喜欢这个项目吗？对这个项目感兴趣吗？欢迎访问原仓库和给他们点上一个star吧！[点我前往原项目仓库](https://github.com/EverythingSuckz/TG-FileStreamBot)。也请给我一个star吧!

> [!TIP]
> Need the English version? [Click me!](https://github.com/EverythingSuckz/TG-FileStreamBot)

---

<h1 align="center">Telegram File Stream Bot <br>Telegram文件流机器人</h1>
<p align="center">
  </a>
  <p align="center">
    <a herf="https://github.com/EverythingSuckz/TG-FileStreamBot">
        <img src="https://filestream.bot/logo.svg" height="100" width="100" alt="File Stream Bot Logo">
    </a>
</p>
  <p align="center"
    A Telegram bot to <b>generate direct link</b> for your Telegram files. <br>一个用于生成直链的Telegram机器人。
    <br />
    << <a href="https://filestream.bot/getting-started">Visit docs 浏览文档</a> |  <a href="https://filestream.bot/support">Support 获取支持（原作者英文社区）</a> >>
  </p>
</p>
      
---

### [👉👉👉全中文手把手喂饭教程👈👈👈](https://tg-fsb.notion.site)

      
### 🛠️ 自动化一键安装

**3.2.0-Ultra 是深度管理版（正式版），主要面向公共机器人；如需简单管理请选择 3.2.0-Pro，自用或不需要管理功能请选择 3.2.0。**

下载：[3.2.0-Ultra 深度管理版（正式版）](https://github.com/yanjie233/TG-FileStreamBot/releases/tag/3.2.0-Ultra) · [3.2.0-Pro 管理版](https://github.com/yanjie233/TG-FileStreamBot/releases/tag/3.2.0-Pro) · [3.2.0 普通版](https://github.com/yanjie233/TG-FileStreamBot/releases/tag/3.2.0)

Linux（Debian / Ubuntu / Alpine）可运行以下任一命令，选择安装 FSB，再选 `1` Pro 管理版、`2` 普通版或 `3` Ultra 深度管理版：

```bash
# 使用 curl 执行
curl -fsSL https://raw.githubusercontent.com/yanjie233/TG-FileStreamBot/main/cn_install.sh | bash
```
```bash
# 如果系统没有 curl，也可以使用 wget 执行
wget -qO- https://raw.githubusercontent.com/yanjie233/TG-FileStreamBot/main/cn_install.sh | bash
```

脚本默认保留已安装的版本类型。切换版本时，请先备份 `/etc/fsb`，运行 `FSB_EDITION=pro bash cn_install.sh install`、`FSB_EDITION=standard bash cn_install.sh install` 或 `FSB_EDITION=ultra bash cn_install.sh install`，检查配置后再启动。macOS 和 Windows 请从上方发布页面下载对应架构的二进制文件。

### Ultra 功能说明（3.2.0-Ultra，正式版）

Ultra 在 Pro 全部功能基础上新增日/周限额、用户组、高级版与兑换码机制：

- **用户组**：免费版（默认）、高级版、管理员。高级版与管理员无限制，黑名单机制保持不变。
- **日限额 / 周限额**：仅对免费版生效，默认 50 文件/日、500 文件/周，可在 `/admin` 管理面板中修改。超出后提示稍后再试，并引导使用 `/me` 或兑换码。
- **`/me` 命令**：展示用户组、今日与本周的「已用/限额」（如 `3/50`）以及剩余可用文件数。消息下方附「🎟 兑换码」按钮，输入 8 位兑换码后按对应有效期开通高级版并解锁无限制。
- **生成 CDK**：`/admin` 管理面板新增「🎟 生成 CDK」，可选择 7 天、15 天、30 天（默认 30 天），生成一次性 8 位高级版激活码。
- **高级版管理**：管理面板可「授予高级版」（7/15/30 天，默认 30 天）、「移除高级版」和查看「高级版用户」。高级版到期自动回到免费版。
- **公告内容**：管理面板「📝 修改公告」可修改 `/start` 回复中的 📢 公告文字，留空会被拒绝。
- 限额、公告、高级版与 CDK 均保存在运行目录的 `fsb-<机器人ID>.db`，请与 `fsb.env` 一起备份。

`/start` 默认回复：

```text
你好，欢迎使用TGFileBot，你可以将文件、图片、表情等发送给我，我将返回一个直链给你。 📢26.12.26:由于廉价的无限流量服务器的下线，目前找不到合适的廉价服务器，目前流量有限，为了保持更稳定的服务，现在加入日限额与周限额，目前定为50文件/日、500文件/周，如果后续还有更多的流量支持，可能会调整。
```

### Pro 功能说明

- 私聊时先加入指定频道，点击「我已加入，重新验证」后再发送文件。每次使用都检查成员身份，退订后不能再生成直链。已生成的 HTTP 直链仍可分享，不会因退订或拉黑失效。
- `/About` 或 `/about` 显示版本、CPU 核心数、服务器内存、Goroutine、近 30 天活跃人数和总使用人数。按通过验证的私聊用户 ID 去重，从启用 Pro 起统计，不是频道订阅人数。
- `/admin` 打开管理面板。管理员可查看名单、拉黑或解封用户、群发文字公告。只有 `ADMIN_ID` 指定的超级管理员可添加或移除管理员。用 `/cancel` 取消待输入的操作或未发送的公告。
- 群发公告必须先预览再确认；只发送给已使用机器人且仍在频道的用户，黑名单和退订用户会跳过。
- 管理数据库保存在运行目录的 `fsb-<机器人ID>.db`，请和 `fsb.env` 一起备份。

### 配置 Pro 版

手动安装请复制 `fsb.sample.env` 为 `fsb.env`，填写 `API_ID`、`API_HASH`、`BOT_TOKEN`、`LOG_CHANNEL` 和下方配置，再执行 `./fsb run`。从普通版升级只需在原配置中补充下方字段并重启。

**把主机器人设为关注频道的管理员，确保能查询成员身份。** 请使用独立的私有存储频道作为 `LOG_CHANNEL`，不要把存储频道的邀请链接发给用户。管理员也须加入关注频道；如果设置了 `ALLOWED_USERS`，请将管理员 ID 加入其中。

```dotenv
ADMIN_ID=123456789
FORCE_CHANNEL=@your_channel
# 使用私有频道时，用下方两行替换上面的 FORCE_CHANNEL
# FORCE_CHANNEL=-1001234567890
# FORCE_CHANNEL_URL=https://t.me/+your_invite_hash
```

---

### Credits  致谢/鸣谢
[@EverythingSuckz](https://github.com/EverythingSuckz/TG-FileStreamBot) 本项目的原始作者

@celestix for gotgproto  
@celestix 用于 gotgproto 相关操作

@divyam234 for his Teldrive Project
@divyam234，感谢他带来的 Teldrive 项目。

@krau for adding image support
@krau，感谢你添加了图片支持功能。

---
### Copyright  版权所有
Copyright (C) 2026 ***EverythingSuckz*** under GNU Affero General Public License.
版权所有 (C) 2026 ***EverythingSuckz***，遵循 GNU Affero 通用公共许可证。

TG-FileStreamBot is Free Software: You can use, study share and improve it at your will. Specifically you can redistribute and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. Also keep in mind that all the forks of this repository MUST BE OPEN-SOURCE and MUST BE UNDER THE SAME LICENSE.
TG-FileStreamBot 
属于自由软件：您可以根据自己的意愿来使用、研究、分享和改进它。具体而言，您可以根据自由软件基金会发布的 GNU Affero 通用公共许可证的条款来重新分发或修改该软件。该许可证的版本可以是 3.0 版，也可以是后续的任何版本。另外，请注意，该软件的所有衍生版本都必须是开源的，并且必须遵循相同的许可证条款。
