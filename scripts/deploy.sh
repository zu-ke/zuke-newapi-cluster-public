#!/bin/bash

# New API Horizon 负载均衡系统一键部署脚本
# 使用方法: ./deploy.sh

set -e

echo "================================"
echo "New API Horizon 负载均衡系统"
echo "一键部署脚本"
echo "================================"
echo

# 颜色定义
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m' # No Color

# 1. 检查依赖
echo "✓ 检查系统依赖..."

if ! command -v docker &> /dev/null; then
    echo -e "${RED}错误: Docker 未安装${NC}"
    echo "请先安装 Docker: https://docs.docker.com/get-docker/"
    exit 1
fi

if ! command -v docker-compose &> /dev/null; then
    echo -e "${RED}错误: Docker Compose 未安装${NC}"
    echo "请先安装 Docker Compose: https://docs.docker.com/compose/install/"
    exit 1
fi

echo -e "${GREEN}✓ Docker 和 Docker Compose 已安装${NC}"

# 2. 生成随机密钥
echo
echo "✓ 生成安全密钥..."

generate_secret() {
    openssl rand -base64 32 | tr -d "=+/" | cut -c1-32
}

SESSION_SECRET=$(generate_secret)
CRYPTO_SECRET=$(generate_secret)
DB_PASSWORD=$(generate_secret)

echo -e "${GREEN}✓ 密钥生成完成${NC}"

# 3. 创建 .env 文件
echo
echo "✓ 创建配置文件..."

cat > .env << EOF
# ===== 数据库配置 =====
DB_PASSWORD=${DB_PASSWORD}
DB_HOST=postgres
DB_PORT=5432
DB_NAME=newapi
DB_USER=newapi

# ===== 密钥配置 =====
SESSION_SECRET=${SESSION_SECRET}
CRYPTO_SECRET=${CRYPTO_SECRET}

# ===== 负载均衡配置 =====
LB_MANAGER_PORT=8080
LB_API_PORT=8081
LB_PROXY_PORT=8082

# ===== 监控配置 =====
MONITOR_INTERVAL=5
METRICS_ENABLED=true

# ===== 自动更新配置 =====
AUTO_UPDATE_ENABLED=true
AUTO_UPDATE_CHECK_INTERVAL=86400
AUTO_UPDATE_TIME=02:00
AUTO_UPDATE_STRATEGY=rolling
CANARY_PERCENTAGE=10
ROLLBACK_ON_FAILURE=true

# ===== 告警配置 =====
ALERT_ENABLED=true
ALERT_CPU_THRESHOLD=80
ALERT_MEMORY_THRESHOLD=80
ALERT_LATENCY_THRESHOLD=5000
ALERT_ERROR_RATE_THRESHOLD=5
WEBHOOK_URL=

# ===== New API 实例数量 =====
INSTANCE_COUNT=2
EOF

echo -e "${GREEN}✓ 配置文件创建完成${NC}"

# 4. 拉取镜像
echo
echo "✓ 拉取 Docker 镜像（可能需要几分钟）..."

docker-compose pull

echo -e "${GREEN}✓ 镜像拉取完成${NC}"

# 5. 启动服务
echo
echo "✓ 启动所有服务..."

docker-compose up -d

echo -e "${GREEN}✓ 服务启动完成${NC}"

# 6. 等待服务就绪
echo
echo "✓ 等待服务就绪..."

sleep 15

# 7. 健康检查
echo
echo "✓ 执行健康检查..."

check_service() {
    local url=$1
    local name=$2

    if curl -f -s "$url" > /dev/null; then
        echo -e "${GREEN}✓ ${name} 运行正常${NC}"
        return 0
    else
        echo -e "${YELLOW}⚠ ${name} 未响应，可能还在启动中${NC}"
        return 1
    fi
}

check_service "http://localhost:3001/health" "New API 实例 1"
check_service "http://localhost:3002/health" "New API 实例 2"
check_service "http://localhost:8080/health" "负载均衡管理器"

# 8. 显示部署信息
echo
echo "================================"
echo -e "${GREEN}✓ 部署完成！${NC}"
echo "================================"
echo
echo "访问地址:"
echo "  - 管理界面: http://localhost:8080"
echo "  - API 接口: http://localhost:8081"
echo "  - 负载均衡代理: http://localhost:8082"
echo
echo "New API 实例:"
echo "  - 实例 1: http://localhost:3001"
echo "  - 实例 2: http://localhost:3002"
echo
echo "数据库信息:"
echo "  - PostgreSQL: localhost:5432"
echo "  - 数据库名: newapi"
echo "  - 用户名: newapi"
echo "  - 密码: ${DB_PASSWORD}"
echo
echo "Redis:"
echo "  - 地址: localhost:6379"
echo
echo "密钥信息 (请妥善保存):"
echo "  - SESSION_SECRET: ${SESSION_SECRET}"
echo "  - CRYPTO_SECRET: ${CRYPTO_SECRET}"
echo
echo "常用命令:"
echo "  - 查看日志: docker-compose logs -f"
echo "  - 停止服务: docker-compose stop"
echo "  - 重启服务: docker-compose restart"
echo "  - 完全清理: docker-compose down -v"
echo
echo "================================"
echo -e "${GREEN}开始使用 New API Horizon 负载均衡系统！${NC}"
echo "================================"
