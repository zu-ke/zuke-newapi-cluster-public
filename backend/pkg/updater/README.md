# 自动更新模块

高性能的 Docker 容器自动更新系统，支持灰度发布、健康检查和自动回滚。

## 功能特性

### 核心功能
- ✅ 检查 Docker Hub 最新版本
- ✅ 灰度更新策略（10% -> 25% -> 50% -> 100%）
- ✅ 实时健康检查验证
- ✅ 失败自动回滚
- ✅ 定时任务调度（Cron）
- ✅ 并发实例更新（最多50个并发）

### 高性能配置
- 🚀 高并发健康检查（1000+ QPS）
- 🚀 HTTP连接池复用（MaxIdleConns: 1000）
- 🚀 快速失败机制（5秒健康检查超时）
- 🚀 灵活的灰度策略配置
- 🚀 自动重试和容错机制

## 快速开始

### 安装依赖

```bash
go get github.com/robfig/cron/v3
go get go.uber.org/zap
```

### 基本使用

```go
package main

import (
    "context"
    "loadbalancer/pkg/updater"
    "go.uber.org/zap"
)

func main() {
    // 加载配置
    config := updater.LoadConfigFromEnv()
    
    // 创建日志
    logger, _ := zap.NewProduction()
    
    // 创建更新器
    u := updater.NewUpdater(config, logger)
    
    // 启动定时更新
    if err := u.Start(); err != nil {
        logger.Fatal("启动失败", zap.Error(err))
    }
    
    // 保持运行
    select {}
}
```

### 命令行工具

```bash
# 编译
go build -o updater cmd/updater/main.go

# 检查最新版本
./updater -check

# 立即执行更新
./updater -update

# 守护进程模式（定时自动更新）
./updater -daemon
```

## 配置说明

### 环境变量配置

所有配置都支持通过环境变量设置：

```bash
# Docker 配置
export DOCKER_REGISTRY="https://registry.hub.docker.com"
export IMAGE_NAME="loadbalancer/app"
export CURRENT_VERSION="latest"

# 健康检查
export HEALTH_CHECK_URL="http://localhost:8080"
export HEALTH_CHECK_PATH="/health"
export HEALTH_TIMEOUT="5s"
export HEALTH_RETRIES="3"

# 定时任务（每5分钟检查一次）
export CRON_EXPRESSION="0 */5 * * * *"
export ENABLE_AUTO_UPDATE="true"

# 性能配置
export MAX_CONCURRENT="50"
export UPDATE_TIMEOUT="10m"
export HTTP_TIMEOUT="30s"

# 回滚配置
export AUTO_ROLLBACK="true"
export ROLLBACK_THRESHOLD="0.2"
```

### 配置文件

参考 `configs/updater.env` 获取完整配置示例。

## 灰度更新流程

1. **检查版本**: 从 Docker Hub 获取最新标签
2. **灰度步骤**:
   - 10%: 更新 10% 实例 -> 健康检查 -> 等待
   - 25%: 更新到 25% -> 健康检查 -> 等待
   - 50%: 更新到 50% -> 健康检查 -> 等待
   - 100%: 完整更新 -> 健康检查
3. **失败处理**: 如果任何步骤失败率超过阈值，自动回滚

## 性能优化

### 并发控制
```go
config := updater.DefaultConfig()
config.MaxConcurrent = 50  // 最多50个实例并发更新
```

### 健康检查优化
```go
// HTTP 客户端配置
Transport: &http.Transport{
    MaxIdleConns:        1000,  // 最大空闲连接
    MaxIdleConnsPerHost: 100,   // 每个主机最大空闲连接
    IdleConnTimeout:     90 * time.Second,
}
```

### 超时设置
- 健康检查超时: 5秒
- 更新操作总超时: 10分钟
- 回滚操作超时: 30秒
- HTTP请求超时: 30秒

## 不同规模集群配置建议

### 小规模集群（10-50个实例）
```bash
MAX_CONCURRENT=10
GRADUAL_STEPS=20,50,100
UPDATE_TIMEOUT=5m
STEP_DELAY=5s
```

### 中等规模集群（50-200个实例）
```bash
MAX_CONCURRENT=30
GRADUAL_STEPS=10,30,60,100
UPDATE_TIMEOUT=10m
STEP_DELAY=10s
```

### 大规模集群（200-1000个实例）
```bash
MAX_CONCURRENT=50
GRADUAL_STEPS=5,10,25,50,100
UPDATE_TIMEOUT=15m
STEP_DELAY=10s
```

### 超大规模集群（1000+个实例）
```bash
MAX_CONCURRENT=100
GRADUAL_STEPS=1,5,10,25,50,100
UPDATE_TIMEOUT=30m
STEP_DELAY=30s
```

## API 参考

### Updater 结构

```go
type Updater struct {
    config    *Config
    logger    *zap.Logger
    cron      *cron.Cron
    client    *http.Client
}
```

### 主要方法

```go
// 启动定时更新
func (u *Updater) Start() error

// 停止更新器
func (u *Updater) Stop()

// 检查并更新
func (u *Updater) CheckAndUpdate(ctx context.Context) error

// 获取最新版本
func (u *Updater) GetLatestVersion(ctx context.Context) (string, error)

// 灰度更新
func (u *Updater) GradualUpdate(ctx context.Context, newVersion string) error

// 健康检查
func (u *Updater) HealthCheck(ctx context.Context, instances []string) error

// 回滚
func (u *Updater) Rollback(ctx context.Context) error
```

## 监控指标

更新器会记录以下关键指标：

- 版本检查次数和结果
- 更新成功/失败次数
- 灰度步骤执行时间
- 健康检查通过率
- 回滚触发次数
- 实例更新延迟

## 安全考虑

1. **权限控制**: 确保运行用户有 Docker 操作权限
2. **镜像验证**: 建议启用 Docker Content Trust
3. **网络安全**: 使用 HTTPS 访问 Docker Registry
4. **回滚策略**: 保留历史版本用于紧急回滚

## 故障排查

### 健康检查失败
```bash
# 检查健康检查端点
curl http://localhost:8080/health

# 查看容器日志
docker logs <container_name>
```

### 更新失败
```bash
# 查看更新器日志
./updater -daemon 2>&1 | tee updater.log

# 检查 Docker 状态
docker ps -a
docker images
```

### 回滚失败
```bash
# 手动回滚到指定版本
docker pull loadbalancer/app:v1.0.0
docker stop <container>
docker rm <container>
docker run -d --name <container> loadbalancer/app:v1.0.0
```

## 测试

```bash
# 运行单元测试
go test -v ./pkg/updater/

# 运行基准测试
go test -bench=. ./pkg/updater/

# 测试覆盖率
go test -cover ./pkg/updater/
```

## 最佳实践

1. **生产环境**
   - 使用守护进程模式
   - 启用自动回滚
   - 设置合理的失败阈值（建议 20%）
   - 监控更新日志

2. **灰度策略**
   - 从小比例开始（5-10%）
   - 每步之间留足观察时间（10-30秒）
   - 大规模集群增加灰度步骤

3. **健康检查**
   - 设置合理的超时时间
   - 实现真实的健康检查端点
   - 包含关键依赖的检查

4. **性能优化**
   - 根据集群规模调整并发数
   - 使用连接池复用
   - 合理设置超时时间

## 许可证

MIT License
