#!/bin/bash
set -euo pipefail

# ============================================================
#  TG-FileStreamBot 一键安装管理脚本
#  仓库: https://github.com/yanjie233/TG-FileStreamBot
# ============================================================

INSTALL_DIR="/etc/fsb"
BINARY_PATH="${INSTALL_DIR}/fsb"
CONFIG_FILE="${INSTALL_DIR}/fsb.env"
LOG_DIR="/var/log/fsb"
SERVICE_NAME="fsb"
REPO="yanjie233/TG-FileStreamBot"
PRO_TAG="3.2.0-Pro"
ULTRA_TAG="3.2.0-Ultra"
STANDARD_TAG="3.2.0"
RELEASE_TAG=""

# 运行时检测
DISTRO=""
ARCH=""
INIT_SYSTEM=""
CURRENT_VERSION=""
DOWNLOADER=""

# 临时文件追踪
TMPFILES=()

# ============================================================
#  颜色与样式
# ============================================================
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
CYAN='\033[0;36m'
BOLD='\033[1m'
DIM='\033[2m'
NC='\033[0m'

info()    { echo -e "${CYAN}[信息]${NC} $*"; }
success() { echo -e "${GREEN}[成功]${NC} $*"; }
warn()    { echo -e "${YELLOW}[警告]${NC} $*"; }
error()   { echo -e "${RED}[错误]${NC} $*" >&2; }

header() {
    echo ""
    echo -e "${BOLD}========================================${NC}"
    echo -e "${BOLD}  $*${NC}"
    echo -e "${BOLD}========================================${NC}"
}

# ============================================================
#  工具函数
# ============================================================

check_root() {
    if [[ $EUID -ne 0 ]]; then
        error "此脚本需要 root 权限运行"
        error "请使用: sudo bash $0"
        exit 1
    fi
}

detect_downloader() {
    if command -v curl &>/dev/null; then
        DOWNLOADER="curl"
    elif command -v wget &>/dev/null; then
        DOWNLOADER="wget"
    else
        error "未找到 curl 或 wget，请先安装"
        exit 1
    fi
}

download_file() {
    local url="$1"
    local output="$2"
    local connect_timeout=90
    local retries=3
    local attempt=0

    while (( attempt < retries )); do
        if [[ "$DOWNLOADER" == "curl" ]]; then
            if curl -fsSL --connect-timeout "$connect_timeout" --retry 2 -o "$output" "$url"; then
                return 0
            fi
        else
            if wget -q --timeout="$connect_timeout" --tries=2 -O "$output" "$url"; then
                return 0
            fi
        fi
        attempt=$((attempt + 1))
        if (( attempt < retries )); then
            warn "下载失败，${attempt}/${retries} 次重试..."
            sleep 2
        fi
    done
    return 1
}

cleanup() {
    for f in "${TMPFILES[@]}"; do
        rm -rf "$f" 2>/dev/null || true
    done
}
trap cleanup EXIT

prompt_input() {
    local msg="$1"
    local default="${2:-}"
    local result

    if [[ -n "$default" ]]; then
        printf '%b%s%b [%b%s%b]: ' "$CYAN" "$msg" "$NC" "$DIM" "$default" "$NC" >&2
    else
        printf '%b%s%b: ' "$CYAN" "$msg" "$NC" >&2
    fi

    read -r result < /dev/tty
    printf '%s\n' "${result:-$default}"
}

prompt_confirm() {
    local msg="$1"
    local default="${2:-N}"
    local hint

    if [[ "${default^^}" == "Y" ]]; then
        hint="Y/n"
    else
        hint="y/N"
    fi

    echo -en "${CYAN}${msg}${NC} [${hint}]: "
    local result
    read -r result < /dev/tty

    if [[ -z "$result" ]]; then
        [[ "${default^^}" == "Y" ]]
    else
        [[ "${result^^}" == "Y" || "$result" == "是" ]]
    fi
}

# ============================================================
#  系统检测
# ============================================================

detect_arch() {
    local machine
    machine=$(uname -m)
    case "$machine" in
        x86_64|amd64)  ARCH="amd64" ;;
        aarch64|arm64) ARCH="arm64" ;;
        *)
            error "不支持的系统架构: $machine"
            error "仅支持 amd64 (x86_64) 和 arm64 (aarch64)"
            exit 1
            ;;
    esac
}

detect_distro() {
    if [[ ! -f /etc/os-release ]]; then
        error "无法检测系统发行版: /etc/os-release 不存在"
        exit 1
    fi

    source /etc/os-release

    case "${ID:-}" in
        debian)
            DISTRO="debian"
            INIT_SYSTEM="systemd"
            ;;
        ubuntu)
            DISTRO="ubuntu"
            INIT_SYSTEM="systemd"
            ;;
        alpine)
            DISTRO="alpine"
            INIT_SYSTEM="openrc"
            ;;
        *)
            error "不支持的发行版: ${ID:-未知}"
            error "仅支持 Debian、Ubuntu、Alpine"
            exit 1
            ;;
    esac

    # 验证 init 系统
    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        if ! command -v systemctl &>/dev/null; then
            error "未找到 systemctl，无法管理服务"
            exit 1
        fi
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        if ! command -v rc-service &>/dev/null; then
            error "未找到 rc-service，请确认 OpenRC 已安装"
            exit 1
        fi
    fi
}

ensure_alpine_deps() {
    if [[ "$DISTRO" == "alpine" ]]; then
        local missing=()
        command -v bash &>/dev/null || missing+=(bash)
        command -v curl &>/dev/null || missing+=(curl)

        if (( ${#missing[@]} > 0 )); then
            info "Alpine 系统正在安装依赖: ${missing[*]}"
            apk add --no-cache "${missing[@]}" 2>/dev/null || {
                error "安装 Alpine 依赖失败"
                exit 1
            }
        fi
    fi
}

get_current_version() {
    if [[ -x "$BINARY_PATH" ]]; then
        local ver
        ver=$("$BINARY_PATH" --version 2>/dev/null | head -1 || true)
        if [[ -n "$ver" ]]; then
            CURRENT_VERSION="$ver"
        else
            CURRENT_VERSION="未知版本"
        fi
    else
        CURRENT_VERSION=""
    fi
}

# ============================================================
#  版本获取
# ============================================================

# Select a published release, never switch an existing ordinary installation to Pro on update.
select_release() {
    local choice="${FSB_EDITION:-}"
    if [[ -z "$choice" ]]; then
        case "$CURRENT_VERSION" in
            *-Ultra) choice=ultra ;;
            *-Pro) choice=pro ;;
            ?*) choice=standard ;;
            *)
                info "1) ${PRO_TAG} 管理版（需管理员 ID、关注频道）"
                info "2) ${STANDARD_TAG} 普通版（无管理功能）"
                info "3) ${ULTRA_TAG} 深度管理版（测试，日/周限额、高级版与 CDK）"
                choice=$(prompt_input "选择版本" "1")
                ;;
        esac
    fi
    case "$choice" in
        1|pro) RELEASE_TAG="$PRO_TAG" ;;
        2|standard) RELEASE_TAG="$STANDARD_TAG" ;;
        3|ultra) RELEASE_TAG="$ULTRA_TAG" ;;
        *) error "请选择 1、2 或 3，或设置 FSB_EDITION=pro / standard / ultra"; return 1 ;;
    esac
}

install_binary() {
    header "安装 TG-FileStreamBot"
    select_release || return 1
    local version="$RELEASE_TAG"
    local binary_name="fsb-linux-${ARCH}"
    local url="https://github.com/${REPO}/releases/download/${version}/${binary_name}"
    info "系统架构: ${ARCH}"
    info "下载地址: ${url}"

    local tmpdir
    tmpdir=$(mktemp -d)
    TMPFILES+=("$tmpdir")
    local tmpfile="${tmpdir}/${binary_name}"

    info "正在下载二进制文件..."
    if ! download_file "$url" "$tmpfile"; then
        error "下载失败，请检查网络连接"
        return 1
    fi

    chmod +x "$tmpfile"

    # 验证二进制可执行
    local reported
    if ! reported=$("$tmpfile" --version 2>/dev/null) || [[ "$reported" != *"$version" ]]; then
        error "无法验证所下载的二进制版本，保留原安装。"
        return 1
    fi

    mkdir -p "$INSTALL_DIR"

    # 如果服务正在运行，先停止
    if service_is_running; then
        info "正在停止当前服务..."
        stop_service_silent
    fi

    mv -f "$tmpfile" "$BINARY_PATH"
    get_current_version
    success "二进制文件已安装到 ${BINARY_PATH}"
    info "版本: ${version}"
}

update_binary() {
    header "更新 TG-FileStreamBot"

    if [[ -z "$CURRENT_VERSION" ]]; then
        warn "未检测到已安装的版本，将执行全新安装"
        install_binary
        return
    fi

    info "当前版本: ${CURRENT_VERSION}"

    install_binary
}

# ============================================================
#  服务管理
# ============================================================

generate_systemd_service() {
    cat > /etc/systemd/system/${SERVICE_NAME}.service << 'UNIT'
[Unit]
Description=TG-FileStreamBot - Telegram 文件流媒体服务
After=network.target

[Service]
Type=simple
WorkingDirectory=/etc/fsb
ExecStart=/etc/fsb/fsb run
Restart=on-failure
RestartSec=5
StandardOutput=journal
StandardError=journal
EnvironmentFile=/etc/fsb/fsb.env

[Install]
WantedBy=multi-user.target
UNIT
}

generate_openrc_service() {
    cat > /etc/init.d/${SERVICE_NAME} << 'INITSCRIPT'
#!/sbin/openrc-run

name="fsb"
description="TG-FileStreamBot - Telegram 文件流媒体服务"
command="/etc/fsb/fsb"
command_args="run"
command_background=true
pidfile="/run/${RC_SVCNAME}.pid"
directory="/etc/fsb"

extra_started_commands="reload"
description_reload="重新加载配置"

depend() {
    need net
    after firewall
}

start_pre() {
    if [ ! -f /etc/fsb/fsb.env ]; then
        eerror "配置文件 /etc/fsb/fsb.env 不存在"
        return 1
    fi
}

reload() {
    einfo "重新加载配置..."
    start_pre || return 1
    stop
    start
}
INITSCRIPT
    chmod +x /etc/init.d/${SERVICE_NAME}
}

install_service() {
    if [[ ! -x "$BINARY_PATH" ]]; then
        error "二进制文件不存在，请先安装"
        return 1
    fi

    if [[ ! -f "$CONFIG_FILE" ]]; then
        warn "配置文件不存在，建议先配置再启动服务"
    fi

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        generate_systemd_service
        systemctl daemon-reload
        systemctl enable ${SERVICE_NAME} &>/dev/null
        success "systemd 服务已安装并设置开机自启"
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        generate_openrc_service
        rc-update add ${SERVICE_NAME} default &>/dev/null
        success "OpenRC 服务已安装并添加到默认运行级别"
    fi
}

service_is_running() {
    if [[ ! -x "$BINARY_PATH" ]]; then
        return 1
    fi
    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        systemctl is-active --quiet ${SERVICE_NAME} 2>/dev/null
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        rc-service ${SERVICE_NAME} status &>/dev/null
    else
        return 1
    fi
}

start_service() {
    header "启动服务"

    if [[ ! -x "$BINARY_PATH" ]]; then
        error "二进制文件不存在，请先安装"
        return 1
    fi

    if [[ ! -f "$CONFIG_FILE" ]]; then
        error "配置文件 ${CONFIG_FILE} 不存在"
        error "请先运行「配置 FSB」"
        return 1
    fi

    if service_is_running; then
        warn "服务已经在运行中"
        return 0
    fi

    # 确保服务已安装
    install_service

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        if systemctl start ${SERVICE_NAME}; then
            success "服务已启动"
        else
            error "服务启动失败，查看日志: journalctl -u ${SERVICE_NAME} -n 20"
            return 1
        fi
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        if rc-service ${SERVICE_NAME} start; then
            success "服务已启动"
        else
            error "服务启动失败，查看日志: tail -20 ${LOG_DIR}/${SERVICE_NAME}.log"
            return 1
        fi
    fi
}

stop_service() {
    header "停止服务"

    if ! service_is_running; then
        warn "服务当前未运行"
        return 0
    fi

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        systemctl stop ${SERVICE_NAME}
        success "服务已停止"
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        rc-service ${SERVICE_NAME} stop
        success "服务已停止"
    fi
}

stop_service_silent() {
    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        systemctl stop ${SERVICE_NAME} 2>/dev/null || true
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        rc-service ${SERVICE_NAME} stop 2>/dev/null || true
    fi
}

install_shortcut() {
    header "创建 fsb 快捷方式"

    local target="/usr/local/bin/fsb"
    # 尝试解析当前脚本的绝对路径
    local src
    if command -v readlink &>/dev/null; then
        src=$(readlink -f "${BASH_SOURCE[0]}" 2>/dev/null || true)
    fi
    src=${src:-"${BASH_SOURCE[0]}"}

    if [[ ! -f "$src" ]]; then
        warn "未能解析当前脚本路径，尝试使用 pwd 下的文件"
        src="$(pwd)/$(basename "$0")"
    fi

    if [[ ! -f "$src" ]]; then
        error "找不到脚本源文件: ${src}"
        return 1
    fi

    cp -f "$src" "$target" || { error "复制到 ${target} 失败"; return 1; }
    chmod +x "$target"
    success "已创建快捷方式: ${target}"
    info "输入 fsb 即可打开管理菜单"
}

remove_shortcut() {
    local target="/usr/local/bin/fsb"
    if [[ -f "$target" ]]; then
        rm -f "$target" && success "已移除快捷方式: ${target}" || warn "删除 ${target} 失败"
    fi
}

restart_service() {
    header "重启服务"

    if [[ ! -x "$BINARY_PATH" ]]; then
        error "二进制文件不存在，请先安装"
        return 1
    fi

    if [[ ! -f "$CONFIG_FILE" ]]; then
        error "配置文件 ${CONFIG_FILE} 不存在"
        return 1
    fi

    install_service

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        systemctl restart ${SERVICE_NAME}
        success "服务已重启"
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        rc-service ${SERVICE_NAME} restart
        success "服务已重启"
    fi
}

post_install_prompt() {
    echo ""
    if prompt_confirm "安装已完成，是否现在创建配置文件并启动服务？" "N"; then
        generate_config
        echo ""
        if prompt_confirm "是否立即启动服务？" "Y"; then
            start_service
        else
            info "已完成安装和配置，服务未启动"
        fi
    else
        info "已完成安装，请稍后手动配置并启动服务"
    fi
}

show_service_status() {
    header "服务状态"

    if [[ ! -x "$BINARY_PATH" ]]; then
        warn "FSB 未安装"
        return 0
    fi

    info "二进制路径: ${BINARY_PATH}"
    info "配置文件: ${CONFIG_FILE}"

    if [[ -n "$CURRENT_VERSION" ]]; then
        info "当前版本: ${CURRENT_VERSION}"
    fi

    if [[ -f "$CONFIG_FILE" ]]; then
        info "配置文件: ${GREEN}已存在${NC}"
    else
        warn "配置文件: 未创建"
    fi

    echo ""
    if service_is_running; then
        echo -e "  服务状态: ${GREEN}● 运行中${NC}"
    else
        echo -e "  服务状态: ${RED}● 已停止${NC}"
    fi

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        echo ""
        systemctl status ${SERVICE_NAME} --no-pager 2>/dev/null || true
    fi
}

view_logs() {
    header "查看日志"

    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        info "使用 Ctrl+C 退出日志查看"
        echo ""
        journalctl -u ${SERVICE_NAME} -f --no-pager
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        local logfile="${LOG_DIR}/${SERVICE_NAME}.log"
        if [[ -f "$logfile" ]]; then
            info "日志文件: ${logfile}"
            info "使用 Ctrl+C 退出日志查看"
            echo ""
            tail -f "$logfile"
        else
            warn "日志文件不存在: ${logfile}"
        fi
    fi
}

# ============================================================
#  配置向导
# ============================================================

read_env_value() {
    local file="$1"
    local key="$2"
    grep -E "^${key}=" "$file" 2>/dev/null | tail -1 | cut -d'=' -f2- || true
}

generate_config() {
    header "FSB 配置文件生成向导"

    local existing_values=()
    if [[ -f "$CONFIG_FILE" ]]; then
        warn "配置文件已存在: ${CONFIG_FILE}"
        echo ""
        echo "  1) 重新生成配置文件"
        echo "  2) 编辑现有配置文件"
        echo "  3) 返回"
        echo ""
        echo -en "${CYAN}请选择 [1-3]${NC}: "
        local choice
        read -r choice < /dev/tty

        case "$choice" in
            1) ;;
            2)
                local editor="${EDITOR:-vi}"
                if command -v "$editor" &>/dev/null; then
                    "$editor" "$CONFIG_FILE"
                    success "配置文件已编辑"
                else
                    warn "未找到编辑器 ${editor}，将使用交互式向导"
                fi
                return 0
                ;;
            *) return 0 ;;
        esac
    fi

    echo ""
    echo -e "${BOLD}[必填] 以下为必须配置的变量${NC}"
    echo -e "${DIM}请从 my.telegram.org 获取 API_ID 和 API_HASH${NC}"
    echo -e "${DIM}请从 @BotFather 获取 BOT_TOKEN${NC}"
    echo ""

    # 读取现有值作为默认值
    local def_api_id="" def_api_hash="" def_bot_token="" def_log_channel=""
    local def_admin_id="" def_force_channel="" def_force_channel_url=""
    local def_port="8080" def_host="" def_hash_length="6"
    local def_use_session="true" def_use_public_ip="false" def_allowed_users=""
    local def_concurrency="4" def_buffer="8" def_timeout="30" def_retries="3"

    if [[ -f "$CONFIG_FILE" ]]; then
        def_api_id=$(read_env_value "$CONFIG_FILE" "API_ID")
        def_api_hash=$(read_env_value "$CONFIG_FILE" "API_HASH")
        def_bot_token=$(read_env_value "$CONFIG_FILE" "BOT_TOKEN")
        def_log_channel=$(read_env_value "$CONFIG_FILE" "LOG_CHANNEL")
        def_admin_id=$(read_env_value "$CONFIG_FILE" "ADMIN_ID")
        def_force_channel=$(read_env_value "$CONFIG_FILE" "FORCE_CHANNEL")
        def_force_channel_url=$(read_env_value "$CONFIG_FILE" "FORCE_CHANNEL_URL")
        def_port=$(read_env_value "$CONFIG_FILE" "PORT")
        def_host=$(read_env_value "$CONFIG_FILE" "HOST")
        def_hash_length=$(read_env_value "$CONFIG_FILE" "HASH_LENGTH")
        def_use_session=$(read_env_value "$CONFIG_FILE" "USE_SESSION_FILE")
        def_use_public_ip=$(read_env_value "$CONFIG_FILE" "USE_PUBLIC_IP")
        def_allowed_users=$(read_env_value "$CONFIG_FILE" "ALLOWED_USERS")
        def_concurrency=$(read_env_value "$CONFIG_FILE" "STREAM_CONCURRENCY")
        def_buffer=$(read_env_value "$CONFIG_FILE" "STREAM_BUFFER_COUNT")
        def_timeout=$(read_env_value "$CONFIG_FILE" "STREAM_TIMEOUT_SEC")
        def_retries=$(read_env_value "$CONFIG_FILE" "STREAM_MAX_RETRIES")
    fi

    # 必填项
    local api_id api_hash bot_token log_channel admin_id force_channel force_channel_url
    while true; do
        api_id=$(prompt_input "请输入 API_ID" "$def_api_id")
        [[ -n "$api_id" ]] && break
        error "API_ID 不能为空"
    done

    while true; do
        api_hash=$(prompt_input "请输入 API_HASH" "$def_api_hash")
        [[ -n "$api_hash" ]] && break
        error "API_HASH 不能为空"
    done

    while true; do
        bot_token=$(prompt_input "请输入 BOT_TOKEN" "$def_bot_token")
        [[ -n "$bot_token" ]] && break
        error "BOT_TOKEN 不能为空"
    done

    while true; do
        log_channel=$(prompt_input "请输入 LOG_CHANNEL (频道 ID，如 -1001234567890)" "$def_log_channel")
        [[ -n "$log_channel" ]] && break
        error "LOG_CHANNEL 不能为空"
    done

    if [[ "$CURRENT_VERSION" == *-Pro || "$CURRENT_VERSION" == *-Ultra || -z "$CURRENT_VERSION" && ( "${FSB_EDITION:-pro}" == pro || "${FSB_EDITION:-pro}" == ultra ) ]]; then
        while true; do
            admin_id=$(prompt_input "请输入超级管理员 Telegram 用户 ID（纯数字）" "$def_admin_id")
            if [[ "$admin_id" =~ ^[1-9][0-9]*$ ]]; then
                break
            fi
            error "管理员 ID 必须是正整数"
        done

        while true; do
            force_channel=$(prompt_input "请输入必须加入的频道（@公开频道用户名，或 -100 开头的频道 ID）" "$def_force_channel")
            if [[ "$force_channel" =~ ^@[a-zA-Z][a-zA-Z0-9_]{0,31}$ || "$force_channel" =~ ^-100[0-9]+$ ]]; then
                break
            fi
            error "频道格式不正确"
        done

        if [[ "$force_channel" =~ ^@ ]]; then
            force_channel_url="https://t.me/${force_channel#@}"
        else
            while true; do
                force_channel_url=$(prompt_input "请输入该私有频道的加入链接（https://t.me/+...）" "$def_force_channel_url")
                if [[ "$force_channel_url" =~ ^https://t\.me/(\+|joinchat/)[a-zA-Z0-9_-]+$ ]]; then
                    break
                fi
                error "加入链接格式不正确"
            done
        fi
    fi

    echo ""
    echo -e "${BOLD}[可选] 以下为可选配置（直接回车使用默认值）${NC}"
    echo ""

    local port host hash_length use_session use_public_ip allowed_users
    local concurrency buffer_count timeout_sec max_retries

    port=$(prompt_input "HTTP 端口" "$def_port")
    host=$(prompt_input "监听地址（留空自动检测）" "$def_host")
    hash_length=$(prompt_input "URL 哈希长度 (5-32)" "$def_hash_length")
    use_session=$(prompt_input "使用会话文件持久化 (true/false)" "$def_use_session")
    use_public_ip=$(prompt_input "使用公网 IP (true/false)" "$def_use_public_ip")
    allowed_users=$(prompt_input "允许的用户 ID（逗号分隔，留空不限制）" "$def_allowed_users")

    echo ""
    echo -e "${BOLD}[流性能] 下载性能调优${NC}"
    echo ""

    concurrency=$(prompt_input "并发流数量" "$def_concurrency")
    buffer_count=$(prompt_input "缓冲块数量" "$def_buffer")
    timeout_sec=$(prompt_input "流超时时间（秒）" "$def_timeout")
    max_retries=$(prompt_input "最大重试次数" "$def_retries")

    # 多机器人支持
    local multi_tokens=()
    echo ""
    if prompt_confirm "是否配置多机器人加速 (MULTI_TOKEN)？" "N"; then
        local token_num=1
        while (( token_num <= 50 )); do
            local token_val
            token_val=$(prompt_input "请输入 MULTI_TOKEN${token_num}（留空停止添加）" "")
            if [[ -z "$token_val" ]]; then
                break
            fi
            multi_tokens+=("MULTI_TOKEN${token_num}=${token_val}")
            token_num=$((token_num + 1))
        done
    fi

    # 写入配置文件
    mkdir -p "$INSTALL_DIR"

    touch "$CONFIG_FILE"
    chmod 600 "$CONFIG_FILE"
    cat > "$CONFIG_FILE" << EOF
# TG-FileStreamBot 配置文件
# 生成时间: $(date '+%Y-%m-%d %H:%M:%S')

# ========== 必填变量 ==========
API_ID=${api_id}
API_HASH=${api_hash}
BOT_TOKEN=${bot_token}
LOG_CHANNEL=${log_channel}

# ========== 可选变量 ==========
DEV=false
PORT=${port}
HASH_LENGTH=${hash_length}
USE_SESSION_FILE=${use_session}
USE_PUBLIC_IP=${use_public_ip}
EOF

    if [[ -n "${admin_id:-}" ]]; then
        printf 'ADMIN_ID=%s\nFORCE_CHANNEL=%s\nFORCE_CHANNEL_URL=%s\n' \
            "$admin_id" "$force_channel" "$force_channel_url" >> "$CONFIG_FILE"
    fi

    if [[ -n "$host" ]]; then
        echo "HOST=${host}" >> "$CONFIG_FILE"
    fi

    if [[ -n "$allowed_users" ]]; then
        echo "ALLOWED_USERS=${allowed_users}" >> "$CONFIG_FILE"
    fi

    cat >> "$CONFIG_FILE" << EOF

# ========== 流性能调优 ==========
STREAM_CONCURRENCY=${concurrency}
STREAM_BUFFER_COUNT=${buffer_count}
STREAM_TIMEOUT_SEC=${timeout_sec}
STREAM_MAX_RETRIES=${max_retries}
EOF

    if (( ${#multi_tokens[@]} > 0 )); then
        echo "" >> "$CONFIG_FILE"
        echo "# ========== 多机器人配置 ==========" >> "$CONFIG_FILE"
        for token_line in "${multi_tokens[@]}"; do
            echo "$token_line" >> "$CONFIG_FILE"
        done
    fi

    echo ""
    success "配置文件已生成: ${CONFIG_FILE}"
}

# ============================================================
#  卸载
# ============================================================

uninstall() {
    header "卸载 TG-FileStreamBot"

    echo ""
    echo -e "${RED}${BOLD}即将删除以下内容:${NC}"
    echo ""

    local items_to_remove=()

    if service_is_running; then
        echo "  ${RED}●${NC} 停止并禁用服务"
        items_to_remove+=("service")
    fi

    if [[ -f "/etc/systemd/system/${SERVICE_NAME}.service" ]]; then
        echo "  ${RED}●${NC} /etc/systemd/system/${SERVICE_NAME}.service"
        items_to_remove+=("systemd")
    fi

    if [[ -f "/etc/init.d/${SERVICE_NAME}" ]]; then
        echo "  ${RED}●${NC} /etc/init.d/${SERVICE_NAME}"
        items_to_remove+=("openrc")
    fi

    if [[ -d "$INSTALL_DIR" ]]; then
        echo "  ${RED}●${NC} ${INSTALL_DIR}/ (二进制、配置、用户名单与统计数据库)"
        items_to_remove+=("install")
    fi

    if [[ -d "$LOG_DIR" ]]; then
        echo "  ${RED}●${NC} ${LOG_DIR}/ (日志)"
        items_to_remove+=("logs")
    fi

    if (( ${#items_to_remove[@]} == 0 )); then
        warn "未找到已安装的 FSB"
        return 0
    fi

    echo ""
    if ! prompt_confirm "确认卸载？此操作不可撤销" "N"; then
        info "已取消卸载"
        return 0
    fi

    echo ""

    # 停止服务
    if [[ "$INIT_SYSTEM" == "systemd" ]]; then
        systemctl stop ${SERVICE_NAME} 2>/dev/null || true
        systemctl disable ${SERVICE_NAME} 2>/dev/null || true
    elif [[ "$INIT_SYSTEM" == "openrc" ]]; then
        rc-service ${SERVICE_NAME} stop 2>/dev/null || true
        rc-update del ${SERVICE_NAME} default 2>/dev/null || true
    fi

    # 删除服务文件
    if [[ -f "/etc/systemd/system/${SERVICE_NAME}.service" ]]; then
        rm -f "/etc/systemd/system/${SERVICE_NAME}.service"
        systemctl daemon-reload 2>/dev/null || true
    fi
    if [[ -f "/etc/init.d/${SERVICE_NAME}" ]]; then
        rm -f "/etc/init.d/${SERVICE_NAME}"
    fi

    # 删除安装目录和日志
    rm -rf "$INSTALL_DIR"
    rm -rf "$LOG_DIR"

    # 删除快捷方式
    remove_shortcut

    CURRENT_VERSION=""
    success "卸载完成"
}

# ============================================================
#  菜单系统
# ============================================================

show_menu() {
    echo ""
    echo -e "${BOLD}========================================${NC}"
    echo -e "${BOLD}  TG-FileStreamBot 管理工具 v1.3.1${NC}"
    echo -e "${BOLD}========================================${NC}"

    # 显示当前状态
    if [[ -n "$CURRENT_VERSION" ]]; then
        echo -e "  版本: ${CYAN}${CURRENT_VERSION}${NC}"
    fi

    local status_text="${RED}未安装${NC}"
    if [[ -x "$BINARY_PATH" ]]; then
        if service_is_running; then
            status_text="${GREEN}运行中${NC}"
        else
            status_text="${YELLOW}已停止${NC}"
        fi
    fi
    echo -e "  状态: ${status_text}"
    echo ""

    local installed=false
    local running=false
    [[ -x "$BINARY_PATH" ]] && installed=true
    service_is_running && running=true

    if [[ "$installed" == "false" ]]; then
        # 未安装状态
        echo "  1) 安装 FSB（Pro / Ultra / 普通版）"
        echo "  0) 退出"
    else
        # 已安装状态
        echo "  1) 重新安装 FSB"
        echo "  2) 更新 FSB"
        echo "  3) 配置 FSB"
        if [[ "$running" == "true" ]]; then
            echo "  4) 重启服务"
            echo "  5) 停止服务"
        else
            echo "  4) 启动服务"
        fi
        echo "  6) 查看状态"
        echo "  7) 查看日志"
        echo "  8) 卸载 FSB"
        echo "  0) 退出"
    fi

    echo -e "${BOLD}========================================${NC}"
}

read_choice() {
    echo -en "${CYAN}请选择操作${NC}: "
    local choice
    read -r choice < /dev/tty

    local installed=false
    local running=false
    [[ -x "$BINARY_PATH" ]] && installed=true
    service_is_running && running=true

    if [[ "$installed" == "false" ]]; then
        case "$choice" in
            1) install_binary; post_install_prompt ;;
            0) echo ""; success "再见！"; exit 0 ;;
            *) warn "无效选择，请输入 0 或 1" ;;
        esac
    else
        case "$choice" in
            1)
                warn "FSB 已安装，将执行重新安装"
                install_binary
                ;;
            2) update_binary ;;
            3) generate_config ;;
            4)
                if [[ "$running" == "true" ]]; then
                    restart_service
                else
                    start_service
                fi
                ;;
            5)
                if [[ "$running" == "true" ]]; then
                    stop_service
                else
                    warn "无效选择"
                fi
                ;;
            6) show_service_status ;;
            7) view_logs ;;
            8) uninstall ;;
            0) echo ""; success "再见！"; exit 0 ;;
            *) warn "无效选择" ;;
        esac
    fi

    get_current_version
}

# ============================================================
#  CLI 参数支持
# ============================================================

cli_main() {
    local cmd="${1:-}"

    check_root
    detect_downloader
    detect_arch
    detect_distro
    ensure_alpine_deps
    get_current_version

    case "$cmd" in
        install)
            install_binary
            install_service
            post_install_prompt
            ;;
        update)
            update_binary
            ;;
        config)
            generate_config
            ;;
        start)
            start_service
            ;;
        stop)
            stop_service
            ;;
        restart)
            restart_service
            ;;
        status)
            show_service_status
            ;;
        logs)
            view_logs
            ;;
        uninstall)
            uninstall
            ;;
        shortcut)
            install_shortcut
            ;;
        *)
            error "未知命令: $cmd"
            echo ""
            echo "用法: $0 [命令]"
            echo ""
            echo "可用命令:"
            echo "  install    安装 FSB（FSB_EDITION=pro、standard 或 ultra）"
            echo "  update     更新 FSB"
            echo "  config     配置 FSB"
            echo "  start      启动服务"
            echo "  stop       停止服务"
            echo "  restart    重启服务"
            echo "  status     查看状态"
            echo "  logs       查看日志"
            echo "  uninstall  卸载 FSB"
            echo ""
            echo "不带参数运行进入交互菜单"
            exit 1
            ;;
    esac
}

# ============================================================
#  主入口
# ============================================================

main() {
    # 支持 CLI 参数
    if [[ $# -gt 0 ]]; then
        cli_main "$1"
        return
    fi

    # 交互模式
    check_root
    detect_downloader
    detect_arch
    detect_distro
    ensure_alpine_deps
    get_current_version

    echo -e "${BOLD}${CYAN}"
    echo "  ╔══════════════════════════════════════╗"
    echo "  ║  TG-FileStreamBot 安装管理工具       ║"
    echo "  ║https://github.com/yanjie233/TG-FileStreamBot║"
    echo "  ╚══════════════════════════════════════╝"
    echo -e "${NC}"
    info "系统: ${DISTRO} | 架构: ${ARCH} | 初始化: ${INIT_SYSTEM}"

    while true; do
        show_menu
        read_choice
    done
}

main "$@"
