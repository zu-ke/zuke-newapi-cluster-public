#!/usr/bin/env bash
#
# ============================================================
#  New API Horizon 负载均衡系统 · 一键部署脚本
#  文件: scripts/deploy.sh
#
#  功能:
#    1. 检查依赖（Docker / Docker Compose）
#    2. 生成随机密钥（SESSION_SECRET / CRYPTO_SECRET / 数据库密码）
#    3. 生成 .env：覆盖全部受支持的环境变量，生产高性能默认值拉满
#    4. 启动所有服务
#    5. 等待容器健康检查，并做 HTTP 探测
#    6. 显示访问地址与常用运维命令
#
#  用法:
#    ./scripts/deploy.sh              # 一键部署
#    ./scripts/deploy.sh --pull       # 部署前拉取最新镜像
#    ./scripts/deploy.sh --force      # 重建 .env（旧文件自动备份，密钥会更换）
#    ./scripts/deploy.sh --env-only   # 只生成 .env，不启动服务
#
#  说明:
#    已存在 .env 时默认保留现有键值，并自动补齐缺失的全部配置项；
#    只有使用 --force 才会整体重置配置并更换随机密钥。
#
#  可用环境变量覆盖:
#    HEALTH_WAIT_TIMEOUT   等待容器健康的超时秒数（默认 300）
#    HTTP_WAIT_TIMEOUT     单个 HTTP 探测的超时秒数（默认 60）
#    HEALTH_CHECK_URLS     自定义 HTTP 探测地址，空格分隔
#    COMPOSE_FILE_PATH     指定 docker-compose 文件路径
#    ENV_FILE              指定 .env 输出路径（默认与 compose 文件同目录）
# ============================================================

set -Eeuo pipefail

# 依赖 bash 4+（关联数组等特性）
if (( BASH_VERSINFO[0] < 4 )); then
  echo "需要 bash 4.0 及以上版本（当前 ${BASH_VERSION}）。" >&2
  exit 1
fi

# ------------------------------------------------------------
# 基础路径与全局变量
# ------------------------------------------------------------
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
SCRIPT_NAME="$(basename -- "${BASH_SOURCE[0]}")"

FORCE_ENV=false
ENV_ONLY=false
PULL_IMAGES=false

COMPOSE_BIN=()
COMPOSE_FILE_PATH="${COMPOSE_FILE_PATH:-}"
COMPOSE_DIR=""
ENV_FILE="${ENV_FILE:-}"

DEFAULT_HEALTH_URLS=(
  "http://localhost:8080/health"
  "http://localhost:8090/"
)

# ------------------------------------------------------------
# 输出样式
# ------------------------------------------------------------
if [[ -t 1 ]]; then
  C_GREEN=$'\033[0;32m'
  C_YELLOW=$'\033[0;33m'
  C_RED=$'\033[0;31m'
  C_BLUE=$'\033[0;36m'
  C_BOLD=$'\033[1m'
  C_RESET=$'\033[0m'
else
  C_GREEN=""
  C_YELLOW=""
  C_RED=""
  C_BLUE=""
  C_BOLD=""
  C_RESET=""
fi

info() { printf '%s[INFO]%s %s\n' "$C_BLUE" "$C_RESET" "$*"; }
ok()   { printf '%s[ OK ]%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn() { printf '%s[WARN]%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2; }
err()  { printf '%s[FAIL]%s %s\n' "$C_RED" "$C_RESET" "$*" >&2; }
die()  { err "$*"; exit 1; }

step() {
  printf '\n%s==> [%s] %s%s\n' "$C_BOLD" "$1" "$2" "$C_RESET"
}

usage() {
  cat <<USAGE
用法: ./${SCRIPT_NAME} [选项]

选项:
  --pull        启动前拉取最新镜像
  --force       重新生成 .env（旧文件自动备份，密钥会更换，请谨慎）
  --env-only    只生成 .env，不启动任何服务
  -h, --help    显示帮助

说明:
  脚本会按顺序查找 docker-compose.yml：
    <项目根>/docker-compose.yml
    <项目根>/backend/docker-compose.yml
    <项目根>/docker/docker-compose.yml
  .env 默认生成在 compose 文件所在目录。
  已存在 .env 时保留现有键值并补齐缺失配置；--force 才会整体重置。
USAGE
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --pull)     PULL_IMAGES=true ;;
      --force|-f) FORCE_ENV=true ;;
      --env-only) ENV_ONLY=true ;;
      -h|--help)  usage; exit 0 ;;
      *)
        err "未知参数: $1"
        usage
        exit 2
        ;;
    esac
    shift
  done
}

# ------------------------------------------------------------
# 定位 compose 文件与 .env 路径
# ------------------------------------------------------------
detect_compose_file() {
  if [[ -z "$COMPOSE_FILE_PATH" ]]; then
    local candidates=(
      "${PROJECT_ROOT}/docker-compose.yml"
      "${PROJECT_ROOT}/docker-compose.yaml"
      "${PROJECT_ROOT}/compose.yml"
      "${PROJECT_ROOT}/compose.yaml"
      "${PROJECT_ROOT}/backend/docker-compose.yml"
      "${PROJECT_ROOT}/backend/docker-compose.yaml"
      "${PROJECT_ROOT}/backend/compose.yml"
      "${PROJECT_ROOT}/backend/compose.yaml"
      "${PROJECT_ROOT}/docker/docker-compose.yml"
      "${PROJECT_ROOT}/docker/docker-compose.yaml"
    )
    local f
    for f in "${candidates[@]}"; do
      if [[ -f "$f" ]]; then
        COMPOSE_FILE_PATH="$f"
        break
      fi
    done
  fi

  if [[ -z "$COMPOSE_FILE_PATH" || ! -f "$COMPOSE_FILE_PATH" ]]; then
    err "未找到 docker-compose.yml / compose.yml"
    err "请将 compose 文件放在项目根目录、backend/ 或 docker/ 下，"
    err "或通过 COMPOSE_FILE_PATH=/path/to/docker-compose.yml 指定。"
    exit 1
  fi

  COMPOSE_FILE_PATH="$(cd -- "$(dirname -- "$COMPOSE_FILE_PATH")" && pwd)/$(basename -- "$COMPOSE_FILE_PATH")"
  COMPOSE_DIR="$(dirname -- "$COMPOSE_FILE_PATH")"

  if [[ -z "$ENV_FILE" ]]; then
    ENV_FILE="${COMPOSE_DIR}/.env"
  fi
}

# ------------------------------------------------------------
# 1) 依赖检查
# ------------------------------------------------------------
check_dependencies() {
  step "1/5" "检查系统依赖"

  if ! command -v docker >/dev/null 2>&1; then
    die "未安装 Docker。请先安装：https://docs.docker.com/get-docker/"
  fi

  if ! docker info >/dev/null 2>&1; then
    die "Docker 已安装，但守护进程未运行。请启动 Docker 后重试。"
  fi

  if docker compose version >/dev/null 2>&1; then
    COMPOSE_BIN=(docker compose)
  elif command -v docker-compose >/dev/null 2>&1; then
    COMPOSE_BIN=(docker-compose)
  else
    die "未安装 Docker Compose。请安装 compose 插件或 docker-compose 后重试。"
  fi

  ok "Docker: $(docker --version 2>/dev/null | head -n1 || true)"
  ok "Compose: $("${COMPOSE_BIN[@]}" version 2>/dev/null | head -n1 || true)"
  ok "Compose 文件: ${COMPOSE_FILE_PATH}"
  ok "配置文件: ${ENV_FILE}"
}

# ------------------------------------------------------------
# 2) 密钥生成 + .env 生成
# ------------------------------------------------------------
generate_secret() {
  local secret=""

  if command -v openssl >/dev/null 2>&1; then
    secret="$(openssl rand -hex 32 2>/dev/null || true)"
  fi

  if [[ -z "$secret" && -r /dev/urandom ]]; then
    secret="$(od -An -N32 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n' || true)"
  fi

  if [[ -z "$secret" ]]; then
    if command -v sha256sum >/dev/null 2>&1; then
      secret="$(printf '%s-%s-%s-%s' "$(date +%s%N)" "$$" "${RANDOM}" "${RANDOM}${RANDOM}" | sha256sum | awk '{print $1}')"
    elif command -v shasum >/dev/null 2>&1; then
      secret="$(printf '%s-%s-%s-%s' "$(date +%s%N)" "$$" "${RANDOM}" "${RANDOM}${RANDOM}" | shasum -a 256 | awk '{print $1}')"
    else
      die "无法生成安全随机数：缺少 openssl / /dev/urandom / sha256sum，请先安装 openssl。"
    fi
  fi

  if [[ ! "$secret" =~ ^[0-9a-f]{64}$ ]]; then
    die "随机密钥格式异常（期望 64 位十六进制），请检查 openssl 是否可用。"
  fi

  printf '%s' "$secret"
}

write_env_template() {
  local session_secret="$1"
  local crypto_secret="$2"
  local db_password="$3"
  local target_file="$4"
  local sed_tmp="${target_file}.tmp.$$"

  cat > "$target_file" <<'ENV_TEMPLATE'
# ============================================================
#  New API Horizon 负载均衡系统 · 环境变量配置
#  生成器: scripts/deploy.sh
#  ------------------------------------------------------------
#  说明:
#    - 覆盖后端全部受支持的环境变量（应用 / 监控采集 / 自动更新 / 数据层）
#    - 生产高性能预设：连接池、并发、缓冲区、限流全部按上限配置
#    - 不针对服务器规格做保守限制，部署后请按实际资源压测复核
#    - 本文件含随机密钥，请妥善保管、备份，切勿提交到版本库
# ============================================================

# ------------------------------------------------------------
# 基础配置
# ------------------------------------------------------------
PORT=3000
SESSION_SECRET=__SESSION_SECRET__
CRYPTO_SECRET=__CRYPTO_SECRET__
TZ=Asia/Shanghai
GIN_MODE=release
# Go 运行时：0 = 使用全部 CPU 核心
GOMAXPROCS=0
# GC 触发阈值（默认 100）；提高到 200 可降低 GC 频率、提升吞吐（用内存换性能）
GOGC=200

# ------------------------------------------------------------
# 数据库配置（PostgreSQL）
# ------------------------------------------------------------
# root compose 使用 DB_PASSWORD；同时提供 POSTGRES_PASSWORD 兼容 backend compose
DB_PASSWORD=__DB_PASSWORD__
POSTGRES_PASSWORD=__DB_PASSWORD__
# 连接池参数直接写入 DSN，与下方 DB_* 保持一致
SQL_DSN="postgresql://newapi:${DB_PASSWORD}@postgres:5432/newapi?sslmode=disable&pool_max_conns=500&pool_min_conns=100"
LOG_SQL_DSN=
DB_HOST=postgres
DB_PORT=5432
DB_NAME=newapi
DB_USER=newapi
DB_MAX_OPEN_CONNS=500
DB_MAX_IDLE_CONNS=200
DB_CONN_MAX_LIFETIME=3600

# ------------------------------------------------------------
# PostgreSQL 容器性能参数（docker-compose 构建/启动参数）
# ------------------------------------------------------------
PG_MAX_CONNECTIONS=1000
PG_SHARED_BUFFERS=8GB
PG_EFFECTIVE_CACHE_SIZE=24GB
PG_WORK_MEM=64MB
PG_MAINTENANCE_WORK_MEM=2GB
PG_MAX_WORKER_PROCESSES=32
PG_MAX_PARALLEL_WORKERS=32
PG_MAX_PARALLEL_WORKERS_PER_GATHER=8
PG_MIN_WAL_SIZE=4GB
PG_MAX_WAL_SIZE=16GB

# ------------------------------------------------------------
# Redis 配置
# ------------------------------------------------------------
REDIS_CONN_STRING="redis://redis:6379/0?pool_size=5000&max_retries=3&dial_timeout=5s"
REDIS_POOL_SIZE=5000
REDIS_MAX_RETRIES=3
REDIS_MIN_RETRY_BACKOFF=8ms
REDIS_MAX_RETRY_BACKOFF=512ms
REDIS_DIAL_TIMEOUT=5s
REDIS_READ_TIMEOUT=3s
REDIS_WRITE_TIMEOUT=3s
REDIS_POOL_TIMEOUT=4s
REDIS_IDLE_TIMEOUT=300s
REDIS_IDLE_CHECK_FREQUENCY=60s

# ------------------------------------------------------------
# Redis 容器性能参数（docker-compose 构建/启动参数）
# ------------------------------------------------------------
REDIS_MAXMEMORY=16gb
REDIS_MAXMEMORY_POLICY=allkeys-lru
REDIS_MAXCLIENTS=50000
REDIS_TCP_BACKLOG=4096

# ------------------------------------------------------------
# 缓存配置
# ------------------------------------------------------------
MEMORY_CACHE_ENABLED=true
CACHE_TTL=7200
CACHE_CLEANUP_INTERVAL=600

# ------------------------------------------------------------
# 同步配置
# ------------------------------------------------------------
SYNC_FREQUENCY=60
# 留空 = 不定期自动更新渠道（降低后台扫描与数据库压力）
CHANNEL_UPDATE_FREQUENCY=
BATCH_UPDATE_ENABLED=true
BATCH_UPDATE_INTERVAL=1

# ------------------------------------------------------------
# 节点配置
# ------------------------------------------------------------
NODE_TYPE=master
CLUSTER_MODE=true

# ------------------------------------------------------------
# 性能优化
# ------------------------------------------------------------
STREAM_OPTIMIZATION_ENABLED=true
MAX_CONCURRENT_REQUESTS=100000
REQUEST_QUEUE_SIZE=500000
WORKER_POOL_SIZE=10000
BUFFER_SIZE=262144

# ------------------------------------------------------------
# 超时配置（秒）
# ------------------------------------------------------------
REQUEST_TIMEOUT=600
CONNECT_TIMEOUT=30
READ_TIMEOUT=600
WRITE_TIMEOUT=600
IDLE_TIMEOUT=300

# ------------------------------------------------------------
# 连接池配置
# ------------------------------------------------------------
KEEP_ALIVE_ENABLED=true
KEEP_ALIVE_TIMEOUT=300
MAX_IDLE_CONNS=10000
MAX_IDLE_CONNS_PER_HOST=2000
MAX_CONNS_PER_HOST=5000

# ------------------------------------------------------------
# HTTP/2 配置
# ------------------------------------------------------------
HTTP2_ENABLED=true
HTTP2_MAX_CONCURRENT_STREAMS=10000

# ------------------------------------------------------------
# 限流配置
# ------------------------------------------------------------
RATE_LIMIT_ENABLED=true
RATE_LIMIT_RPS=100000
RATE_LIMIT_BURST=200000

# ------------------------------------------------------------
# 日志配置
# ------------------------------------------------------------
LOG_LEVEL=info
LOG_FORMAT=json
LOG_SQL_ENABLED=false
ACCESS_LOG_ENABLED=true
SLOW_QUERY_THRESHOLD=1000

# ------------------------------------------------------------
# 监控配置
# ------------------------------------------------------------
METRICS_ENABLED=true
METRICS_PORT=9090
HEALTH_CHECK_ENABLED=true
HEALTH_CHECK_INTERVAL=5

# ------------------------------------------------------------
# 告警配置
# ------------------------------------------------------------
ALERT_ENABLED=true
ALERT_CPU_THRESHOLD=90
ALERT_MEMORY_THRESHOLD=90
ALERT_LATENCY_THRESHOLD=5000
ALERT_ERROR_RATE_THRESHOLD=5

# ------------------------------------------------------------
# Webhook 配置（留空则不推送）
# ------------------------------------------------------------
WEBHOOK_URL=
WEBHOOK_TIMEOUT=10

# ------------------------------------------------------------
# 安全配置
# ------------------------------------------------------------
CORS_ENABLED=true
CORS_ALLOW_ORIGINS=*
TRUSTED_PROXIES=

# ------------------------------------------------------------
# 自动更新配置
# ------------------------------------------------------------
AUTO_UPDATE_ENABLED=true
AUTO_UPDATE_CHECK_INTERVAL=86400
AUTO_UPDATE_TIME=02:00
AUTO_UPDATE_STRATEGY=rolling
CANARY_PERCENTAGE=10
UPDATE_TIMEOUT=1800
ROLLBACK_ON_FAILURE=true

# ------------------------------------------------------------
# 负载均衡配置
# ------------------------------------------------------------
LB_ALGORITHM=weighted_least_conn
LB_CPU_WEIGHT=0.3
LB_MEMORY_WEIGHT=0.2
LB_CONNECTION_WEIGHT=0.3
LB_LATENCY_WEIGHT=0.2
LB_HEALTH_CHECK_INTERVAL=5
LB_UNHEALTHY_THRESHOLD=3
LB_HEALTHY_THRESHOLD=2

# ------------------------------------------------------------
# 熔断器配置
# ------------------------------------------------------------
CIRCUIT_BREAKER_ENABLED=true
CIRCUIT_BREAKER_THRESHOLD=50
CIRCUIT_BREAKER_TIMEOUT=30
CIRCUIT_BREAKER_MAX_REQUESTS=100

# ------------------------------------------------------------
# 重试策略配置
# ------------------------------------------------------------
RETRY_ENABLED=true
RETRY_MAX_ATTEMPTS=3
RETRY_INITIAL_BACKOFF=100
RETRY_MAX_BACKOFF=5000
RETRY_MULTIPLIER=2

# ------------------------------------------------------------
# 其他配置
# ------------------------------------------------------------
ENABLE_SWAGGER=false
DEBUG_MODE=false
GRACEFUL_SHUTDOWN_TIMEOUT=60

# ------------------------------------------------------------
# 部署拓扑与端口
# ------------------------------------------------------------
LB_MANAGER_PORT=8080
LB_API_PORT=8081
LB_PROXY_PORT=8082
LB_DASHBOARD_PORT=8090
MONITOR_INTERVAL=5
INSTANCE_COUNT=2

# ------------------------------------------------------------
# 镜像与构建参数（docker-compose 构建时使用）
# ------------------------------------------------------------
GOPROXY=https://goproxy.cn,direct
GO_IMAGE=golang:1.26-alpine
RUNTIME_IMAGE=alpine:3.20
NODE_IMAGE=node:22-alpine
NGINX_IMAGE=nginx:1.27-alpine
MANAGER_IMAGE=zukedog/zuke-newapi-cluster-manager:latest
DASHBOARD_IMAGE=zukedog/zuke-newapi-cluster-dashboard:latest
AUTO_UPDATE_IMAGE=calciumion/new-api-horizon:latest

# ------------------------------------------------------------
# New API 服务（new-api 镜像支持的高吞吐参数）
# ------------------------------------------------------------
CHANNEL_TEST_FREQUENCY=300
GLOBAL_RATE_LIMIT=1000000
GLOBAL_API_RATE_LIMIT=1000000
ENABLE_METRIC=true
ENABLE_CHANNEL_CACHING=true
ENABLE_MODEL_CACHING=true
STREAMING_TIMEOUT=300

# ------------------------------------------------------------
# 监控采集器（pkg/monitor，全部拉高）
# ------------------------------------------------------------
MONITOR_COLLECT_INTERVAL=2s
MONITOR_SSH_MAX_CONNECTIONS=500
MONITOR_SSH_CONNECTION_TIMEOUT=10s
MONITOR_SSH_COMMAND_TIMEOUT=5s
MONITOR_SSH_KEEPALIVE_INTERVAL=30s
MONITOR_SSH_MAX_RETRIES=3
MONITOR_SSH_RETRY_DELAY=1s
MONITOR_DOCKER_API_VERSION=1.41
MONITOR_DOCKER_HOST=unix:///var/run/docker.sock
MONITOR_DOCKER_REQUEST_TIMEOUT=10s
MONITOR_DOCKER_MAX_CONCURRENT=200
MONITOR_HTTP_MAX_IDLE_CONNS=1000
MONITOR_HTTP_MAX_IDLE_CONNS_PER_HOST=500
MONITOR_HTTP_IDLE_CONN_TIMEOUT=90s
MONITOR_HTTP_REQUEST_TIMEOUT=10s
MONITOR_HTTP_MAX_RETRIES=3
MONITOR_HTTP_RETRY_DELAY=500ms
MONITOR_METRICS_BUFFER_SIZE=100000
MONITOR_WORKER_POOL_SIZE=1000
MONITOR_BATCH_SIZE=500
MONITOR_BATCH_FLUSH_INTERVAL=1s
MONITOR_CHANNEL_BUFFER_SIZE=10000
MONITOR_ENABLE_PARALLEL_COLLECT=true
MONITOR_ENABLE_METRICS_CACHE=true
MONITOR_METRICS_CACHE_TTL=2s
MONITOR_ENABLE_COMPRESSION=true
MONITOR_ENABLE_PIPELINING=true
MONITOR_MAX_CPU_SAMPLE_RATE=100
MONITOR_MAX_MEMORY_SAMPLE_RATE=100
MONITOR_MAX_NETWORK_SAMPLE_RATE=100
MONITOR_MAX_DISK_SAMPLE_RATE=100

# ------------------------------------------------------------
# 自动更新器（pkg/updater，读取下列环境变量）
# ------------------------------------------------------------
DOCKER_REGISTRY=https://registry.hub.docker.com
IMAGE_NAME=calciumion/new-api
CURRENT_VERSION=latest
HEALTH_CHECK_URL=http://localhost:3001
HEALTH_CHECK_PATH=/api/status
CRON_EXPRESSION="0 */5 * * * *"
# AUTO_UPDATE_CRON 为 CRON_EXPRESSION 的兜底别名，保持两者一致
AUTO_UPDATE_CRON="0 */5 * * * *"
ENABLE_AUTO_UPDATE=true
AUTO_ROLLBACK=true

# ------------------------------------------------------------
# 自动更新器扩展参数（configs/updater.env 同名配置，最大并发拉满）
# ------------------------------------------------------------
GRADUAL_STEPS=5,10,25,50,100
STEP_DELAY=10s
HEALTH_TIMEOUT=5s
HEALTH_RETRIES=3
MAX_CONCURRENT=100
ROLLBACK_TIMEOUT=30s
HTTP_TIMEOUT=30s
ROLLBACK_THRESHOLD=0.2
ENV_TEMPLATE

  sed \
    -e "s|__SESSION_SECRET__|${session_secret}|g" \
    -e "s|__CRYPTO_SECRET__|${crypto_secret}|g" \
    -e "s|__DB_PASSWORD__|${db_password}|g" \
    "$target_file" > "$sed_tmp"

  mv "$sed_tmp" "$target_file"
}

# 将旧 .env 中的键值合并进新模板：
#   - 现有键值一律保留（不轮换密钥、不改动已有配置）
#   - 模板中缺失的键用高性能默认值补齐
#   - 旧文件中模板之外的键追加保留
merge_env_file() {
  local old_env="$1"
  local new_env="$2"
  local merged="${new_env}.merged"
  local -A old_values=()
  local -A seen=()
  local line key required_key

  while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line%$'\r'}"
    [[ -z "$line" || "$line" == \#* ]] && continue
    if [[ "$line" =~ ^([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]]; then
      old_values["${BASH_REMATCH[1]}"]="${BASH_REMATCH[2]}"
    fi
  done < "$old_env"

  # 密钥类变量为空视为未配置，改用新生成的值，避免 compose 的 :? 校验失败
  for required_key in SESSION_SECRET CRYPTO_SECRET DB_PASSWORD POSTGRES_PASSWORD; do
    if [[ -z "${old_values[$required_key]:-}" ]]; then
      unset "old_values[$required_key]"
    fi
  done

  # 两套 compose 的数据库密码变量名保持同值
  if [[ -z "${old_values[DB_PASSWORD]+x}" && -n "${old_values[POSTGRES_PASSWORD]+x}" ]]; then
    old_values[DB_PASSWORD]="${old_values[POSTGRES_PASSWORD]}"
  elif [[ -z "${old_values[POSTGRES_PASSWORD]+x}" && -n "${old_values[DB_PASSWORD]+x}" ]]; then
    old_values[POSTGRES_PASSWORD]="${old_values[DB_PASSWORD]}"
  fi

  {
    while IFS= read -r line || [[ -n "$line" ]]; do
      if [[ "$line" =~ ^([A-Za-z_][A-Za-z0-9_]*)= ]]; then
        key="${BASH_REMATCH[1]}"
        if [[ -n "${old_values[$key]+x}" ]]; then
          printf '%s=%s\n' "$key" "${old_values[$key]}"
          seen["$key"]=1
        else
          printf '%s\n' "$line"
        fi
      else
        printf '%s\n' "$line"
      fi
    done < "$new_env"

    if (( ${#old_values[@]} > 0 )); then
      local -a extra_keys=()
      for key in "${!old_values[@]}"; do
        [[ -n "${seen[$key]+x}" ]] || extra_keys+=("$key")
      done
      if (( ${#extra_keys[@]} > 0 )); then
        printf '\n# ----- 旧配置中模板之外的自定义变量（保留） -----\n'
        while IFS= read -r key; do
          printf '%s=%s\n' "$key" "${old_values[$key]}"
        done < <(printf '%s\n' "${extra_keys[@]}" | sort)
      fi
    fi
  } > "$merged"

  mv "$merged" "$new_env"
}

prepare_env_file() {
  step "2/5" "生成随机密钥并创建 .env"

  local session_secret crypto_secret db_password
  info "生成 SESSION_SECRET / CRYPTO_SECRET / 数据库密码（64 位十六进制）..."
  session_secret="$(generate_secret)"
  crypto_secret="$(generate_secret)"
  db_password="$(generate_secret)"

  local template_file
  template_file="$(mktemp "${TMPDIR:-/tmp}/newapi-env.XXXXXX")"
  info "渲染覆盖全部受支持环境变量的高性能默认配置..."
  write_env_template "$session_secret" "$crypto_secret" "$db_password" "$template_file"

  if [[ -f "$ENV_FILE" ]]; then
    local backup="${ENV_FILE}.bak.$(date +%Y%m%d%H%M%S)"
    cp -p "$ENV_FILE" "$backup"
    warn "已备份旧配置到: ${backup}"

    if [[ "$FORCE_ENV" == "true" ]]; then
      mv "$template_file" "$ENV_FILE"
      warn "--force 已重置全部配置并更换密钥；"
      warn "若沿用已有的 PostgreSQL 数据卷，请同步更新数据库密码，否则服务将无法连接数据库。"
    else
      info "检测到已有 ${ENV_FILE}：保留现有键值，补齐缺失的高性能配置项..."
      merge_env_file "$ENV_FILE" "$template_file"
      mv "$template_file" "$ENV_FILE"
      ok "已合并为完整配置（现有键值保持不变）"
    fi
  else
    mv "$template_file" "$ENV_FILE"
    ok "配置文件已生成: ${ENV_FILE}"
  fi

  chmod 600 "$ENV_FILE" 2>/dev/null || true
}

# ------------------------------------------------------------
# compose 封装
# ------------------------------------------------------------
compose() {
  "${COMPOSE_BIN[@]}" \
    --project-directory "$COMPOSE_DIR" \
    --env-file "$ENV_FILE" \
    -f "$COMPOSE_FILE_PATH" \
    "$@"
}

# ------------------------------------------------------------
# 4) 启动服务
# ------------------------------------------------------------
start_services() {
  step "3/5" "启动所有服务"

  if [[ "$PULL_IMAGES" == "true" ]]; then
    info "拉取最新镜像..."
    compose pull
    ok "镜像拉取完成"
  fi

  info "执行 compose up -d --remove-orphans ..."
  compose up -d --remove-orphans
  ok "所有服务已启动"

  compose ps || true
}

# ------------------------------------------------------------
# 5) 等待健康检查
# ------------------------------------------------------------
wait_for_services_healthy() {
  local timeout="${HEALTH_WAIT_TIMEOUT:-300}"
  if [[ ! "$timeout" =~ ^[0-9]+$ ]]; then
    timeout=300
  fi

  local deadline=$(( $(date +%s) + timeout ))
  local -a ids=()
  local container_id status health ready total abnormal
  local spinner='|/-\'
  local spin_idx=0

  info "等待容器进入 healthy 状态（最长 ${timeout}s，每 3s 轮询）..."

  while true; do
    ids=()
    while IFS= read -r container_id; do
      [[ -n "$container_id" ]] && ids+=("$container_id")
    done < <(compose ps -a -q 2>/dev/null || true)

    total=${#ids[@]}
    ready=0
    abnormal=0

    if (( total > 0 )); then
      for container_id in "${ids[@]}"; do
        status="$(docker inspect -f '{{.State.Status}}' "$container_id" 2>/dev/null || echo unknown)"
        health="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$container_id" 2>/dev/null || echo none)"

        if [[ "$status" == "running" && ( "$health" == "healthy" || "$health" == "none" ) ]]; then
          ready=$((ready + 1))
        elif [[ "$status" == "exited" || "$status" == "dead" ]]; then
          abnormal=$((abnormal + 1))
        fi
      done
    fi

    if (( total > 0 && ready == total )); then
      printf '\r\033[K'
      return 0
    fi

    if (( abnormal > 0 )); then
      printf '\r\033[K'
      err "检测到 ${abnormal} 个容器已退出或处于 dead 状态。"
      return 1
    fi

    if (( $(date +%s) >= deadline )); then
      printf '\r\033[K'
      err "等待超时（${timeout}s）：${ready}/${total} 个容器已就绪。"
      compose ps || true
      return 1
    fi

    printf '\r%s 就绪 %s/%s，剩余约 %ss ...' \
      "${spinner:spin_idx%4:1}" "$ready" "$total" "$((deadline - $(date +%s)))"
    spin_idx=$((spin_idx + 1))
    sleep 3
  done
}

http_probe() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 5 -o /dev/null "$url" >/dev/null 2>&1
  elif command -v wget >/dev/null 2>&1; then
    wget -q --spider --timeout=5 "$url" >/dev/null 2>&1
  else
    return 2
  fi
}

probe_http_endpoints() {
  if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    warn "未检测到 curl/wget，跳过 HTTP 探测（容器健康检查已通过）。"
    return 0
  fi

  local urls_spec="${HEALTH_CHECK_URLS:-}"
  local -a urls=()
  if [[ -n "$urls_spec" ]]; then
    read -r -a urls <<< "$urls_spec"
  else
    urls=("${DEFAULT_HEALTH_URLS[@]}")
  fi

  local wait_seconds="${HTTP_WAIT_TIMEOUT:-60}"
  if [[ ! "$wait_seconds" =~ ^[0-9]+$ ]]; then
    wait_seconds=60
  fi

  local url deadline
  for url in "${urls[@]}"; do
    deadline=$(( $(date +%s) + wait_seconds ))
    local passed=false
    while true; do
      if http_probe "$url"; then
        passed=true
        break
      fi
      if (( $(date +%s) >= deadline )); then
        break
      fi
      sleep 2
    done

    if [[ "$passed" == "true" ]]; then
      ok "HTTP 探测通过: ${url}"
    else
      warn "HTTP 探测未通过: ${url}（容器已健康，可能是路由/端口未就绪）"
    fi
  done
}

# ------------------------------------------------------------
# 6) 部署结果与访问地址
# ------------------------------------------------------------
env_value() {
  local key="$1"
  local default_value="$2"
  local value=""

  if [[ -f "$ENV_FILE" ]]; then
    value="$(grep -E "^${key}=" "$ENV_FILE" 2>/dev/null | tail -n1 | cut -d= -f2- || true)"
    value="${value%\"}"
    value="${value#\"}"
  fi

  if [[ -n "$value" ]]; then
    printf '%s' "$value"
  else
    printf '%s' "$default_value"
  fi
}

print_access_info() {
  local server_ip=""
  server_ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  if [[ -z "$server_ip" ]]; then
    server_ip="<服务器IP>"
  fi

  local compose_display="${COMPOSE_BIN[*]}"
  local manager_port api_port proxy_port dashboard_port
  manager_port="$(env_value LB_MANAGER_PORT 8080)"
  api_port="$(env_value LB_API_PORT 8081)"
  proxy_port="$(env_value LB_PROXY_PORT 8082)"
  dashboard_port="$(env_value LB_DASHBOARD_PORT 8090)"

  step "5/5" "部署完成"

  cat <<EOF
${C_GREEN}${C_BOLD}所有服务已启动并通过健康检查。${C_RESET}

${C_BOLD}访问地址（本机）${C_RESET}
  管理界面    : http://localhost:${manager_port}
  API 接口    : http://localhost:${api_port}
  LB 代理入口 : http://localhost:${proxy_port}
  监控面板    : http://localhost:${dashboard_port}
  健康检查    : http://localhost:${manager_port}/health

${C_BOLD}访问地址（外部）${C_RESET}
  http://${server_ip}:${manager_port}
  http://${server_ip}:${dashboard_port}

${C_BOLD}集群内部服务（仅容器网络）${C_RESET}
  PostgreSQL : postgres:5432   库: newapi   用户: newapi
  Redis      : redis:6379
  New API    : instance-1:3000   instance-2:3000

${C_BOLD}配置与运维${C_RESET}
  配置文件   : ${ENV_FILE}
               （含随机密钥，权限 600，请妥善备份，不要提交到版本库）
  查看状态   : cd "${COMPOSE_DIR}" && ${compose_display} ps
  查看日志   : cd "${COMPOSE_DIR}" && ${compose_display} logs -f --tail=100
  停止服务   : cd "${COMPOSE_DIR}" && ${compose_display} down
  重新部署   : ./${SCRIPT_NAME}
  更新镜像   : ./${SCRIPT_NAME} --pull

  说明: 若修改了端口映射或使用自定义 compose 文件，请以
        "${compose_display} ps" 的输出为准。
EOF
}

# ------------------------------------------------------------
# 主流程
# ------------------------------------------------------------
main() {
  parse_args "$@"

  printf '%s\n' "============================================================"
  printf '%s\n' "  New API Horizon 负载均衡系统 · 一键部署"
  printf '%s\n' "  高性能生产配置（连接池 / 并发 / 缓存 全部拉满）"
  printf '%s\n' "============================================================"
  printf '  项目根目录: %s\n' "$PROJECT_ROOT"

  detect_compose_file

  if [[ "$ENV_ONLY" == "true" ]]; then
    prepare_env_file
    ok ".env 已就绪（--env-only 模式，未启动服务）。"
    exit 0
  fi

  check_dependencies
  prepare_env_file
  start_services

  step "4/5" "等待健康检查"
  if ! wait_for_services_healthy; then
    err "健康检查未通过，输出最近 80 行日志："
    compose logs --tail=80 2>/dev/null || true
    die "部署未完成：请排查上方日志后重新执行 ./${SCRIPT_NAME}"
  fi
  ok "全部容器健康"

  probe_http_endpoints
  print_access_info
}

main "$@"
