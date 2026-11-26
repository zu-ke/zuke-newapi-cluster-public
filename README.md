# New API Horizon 高性能负载均衡管理系统

基于 [new-api-horizon](https://github.com/Calcium-Ion/new-api-horizon) 的多实例集群管理平台：按服务器**实时性能**分配流量，支持一键部署、每晚自动检查更新并滚动升级。

## 功能

| 模块 | 说明 |
|------|------|
| 集群总览 | 节点数、RPS、P95/P99 延迟、错误率、在途请求、健康度实时展示 |
| 服务器管理 | SSH 接入远程服务器（密码/私钥），部署实例、查看日志、删除 |
| 智能负载均衡 | 加权最小连接 + 实时性能评分（CPU 30% / 内存 20% / 连接 30% / 延迟 20%），空闲时轮询，负载高时自动降权 |
| 监控采集 | 通过 SSH 采集远程容器 CPU/内存，HTTP `/metrics` 采集应用指标，5 秒一轮 |
| 配置管理 | 89 项环境变量分类维护，内置一套「上线即拉满」的高性能默认值 |
| 版本更新 | 每晚 02:00 检查 Docker Hub，有新版本则按滚动/灰度策略自动更新，失败自动回滚 |
| 系统更新 | 管理器自身与节点 Agent 的升级、实例迁移 |
| 告警通知 | CPU / 内存 / 延迟 / 错误率阈值告警，Webhook 推送 |
| 审计日志 | 全部管理操作留痕 |

## 快速开始

```bash
cp config/env.high-performance .env
# 修改 .env 中的 DB_PASSWORD
docker compose up -d
```

默认拉取已发布的镜像（本地没有时自动构建）：

| 镜像 | 说明 |
|------|------|
| `zukedog/zuke-newapi-cluster-manager` | 负载均衡管理器 |
| `zukedog/zuke-newapi-cluster-dashboard` | 管理面板 |

| 入口 | 地址 |
|------|------|
| 管理界面 | http://localhost:8090 |
| 管理 API | http://localhost:8080 |
| 流量代理 | http://localhost:8082 |
| 两个 new-api 实例 | 集群内 instance-1:3000 / instance-2:3000 |

对外只需把域名的反向代理指向 **8082**，流量会按各实例的实时负载自动分配。

## 架构

```
                        ┌─────────────────────┐
   客户端 ──► :8082 ──► │ 负载均衡代理 (Go)    │
                        │ 加权最小连接+性能评分 │
                        └──────┬──────┬───────┘
                               │      │
                   ┌───────────▼──┐ ┌─▼────────────┐
                   │ instance-1   │ │ instance-2   │  new-api-horizon
                   └──────┬───────┘ └──────┬───────┘
                          │                │
                   ┌──────▼────────────────▼──────┐
                   │ PostgreSQL          Redis    │
                   └──────────────────────────────┘

   管理端 :8080 ──► 监控采集(SSH/HTTP) ──► 更新器(Cron 02:00) ──► Docker
```

## 目录结构

```
backend/
  main.go                    # 管理器入口：API、指标、代理启动
  pkg/loadbalancer/          # 加权最小连接算法 + 性能评分
  pkg/proxy/                 # 反向代理（SSE 友好、连接池、故障转移）
  pkg/monitor/               # SSH / docker stats / HTTP 指标采集
  pkg/deploy/                # SSH 一键部署 new-api-horizon
  pkg/updater/               # 每晚检查 + 灰度/滚动更新 + 回滚
  pkg/models/                # 数据模型
frontend/                    # React + Tailwind + ECharts 管理界面
config/env.high-performance  # 全套高性能环境变量模板
docker-compose.yml           # 完整编排（Postgres/Redis/双实例/管理器/面板）
scripts/deploy.sh            # 一键部署脚本（自动生成密钥）
```

## 负载均衡策略

综合评分（0-100）由四项加权得出：

```
score = (1 - CPU%)×0.30 + (1 - 内存%)×0.20
      + (1 - 连接数/上限)×0.30 + (1 - P95延迟/上限)×0.20
      - 错误率×5
```

- 每 3 秒刷新一次评分，权重随负载平滑调整（高负载降权 20%，恢复时回升 10%）
- 分数并列时按“被选中次数”轮转，保证空闲期流量均分
- 连续失败 3 次标记不健康并跳过；恢复后重新接入

权重可通过环境变量调整：`LB_CPU_WEIGHT`、`LB_MEMORY_WEIGHT`、`LB_CONNECTION_WEIGHT`、`LB_LATENCY_WEIGHT`。

## 自动更新

```bash
AUTO_UPDATE_ENABLED=true
AUTO_UPDATE_CRON=0 0 2 * * *     # 每晚 02:00:00（六段式，带秒）
AUTO_UPDATE_STRATEGY=rolling     # rolling | canary | immediate
CANARY_PERCENTAGE=10
ROLLBACK_ON_FAILURE=true
AUTO_UPDATE_IMAGE=calciumion/new-api-horizon:latest
```

流程：检查 Docker Hub 最新 tag → 拉取镜像 → 灰度实例更新并健康检查（30 秒）→ 通过后更新其余实例 → 任一步失败自动回滚并告警。

也可用独立 CLI 手动触发：

```bash
go run ./cmd/updater -check     # 仅检查
go run ./cmd/updater -update    # 立即更新
go run ./cmd/updater -daemon    # 常驻按 cron 执行
```

## 高性能默认值

`config/env.high-performance` 已按「不考虑服务器大小、上线即拉满」配置，关键项：

- Redis 连接池 2000、Postgres 连接池 200/50、`shared_buffers=2GB`
- `MAX_CONCURRENT_REQUESTS=10000`、`WORKER_POOL_SIZE=1000`、`BUFFER_SIZE=64KB`
- `STREAM_OPTIMIZATION_ENABLED=true`（Horizon 流式优化，省约 5% CPU）
- Keep-Alive、HTTP/2、批量落库、内存缓存全部开启

按实际机器规格调小前，请先压测确认内存占用。

## 开发

```bash
# 后端
cd backend && go run .

# 前端（代理到本地 8081）
cd frontend && npm install && npm run dev
```

## 已验证

- 后端 `go build ./...`、`go vet ./...` 通过
- 前端 `tsc --noEmit`、`vite build` 通过
- 冒烟测试：`/health` 正常；双后端轮询转发正常；后端全挂时返回 502
- `docker compose config` 校验通过
