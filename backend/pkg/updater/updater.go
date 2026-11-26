package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
)

const (
	// 高性能配置常量
	DefaultCheckInterval        = "0 0 2 * * *"        // 每天凌晨 2:00 检查一次
	DefaultHealthCheckTimeout   = 5 * time.Second      // 健康检查超时
	DefaultHealthCheckRetries   = 3                    // 健康检查重试次数
	DefaultRollbackTimeout      = 30 * time.Second     // 回滚超时
	DefaultUpdateTimeout        = 10 * time.Minute     // 更新超时
	DefaultHTTPTimeout          = 30 * time.Second     // HTTP请求超时
	DefaultMaxConcurrentUpdates = 50                   // 最大并发更新数
	DefaultGradualStepDelay     = 10 * time.Second     // 灰度步骤延迟
)

// Config 更新器配置
type Config struct {
	// Docker配置
	DockerRegistry   string `json:"docker_registry"`    // Docker仓库地址
	ImageName        string `json:"image_name"`         // 镜像名称
	CurrentVersion   string `json:"current_version"`    // 当前版本

	// 灰度更新配置
	GradualSteps     []int  `json:"gradual_steps"`      // 灰度步骤百分比 [10, 25, 50, 100]
	StepDelay        time.Duration `json:"step_delay"` // 每步之间的延迟

	// 健康检查配置
	HealthCheckURL   string        `json:"health_check_url"`     // 健康检查URL
	HealthCheckPath  string        `json:"health_check_path"`    // 健康检查路径
	HealthTimeout    time.Duration `json:"health_timeout"`       // 健康检查超时
	HealthRetries    int           `json:"health_retries"`       // 健康检查重试次数

	// 调度配置
	CronExpression   string        `json:"cron_expression"`      // Cron表达式
	EnableAutoUpdate bool          `json:"enable_auto_update"`   // 启用自动更新

	// 性能配置
	MaxConcurrent    int           `json:"max_concurrent"`       // 最大并发更新数
	UpdateTimeout    time.Duration `json:"update_timeout"`       // 更新超时
	RollbackTimeout  time.Duration `json:"rollback_timeout"`     // 回滚超时
	HTTPTimeout      time.Duration `json:"http_timeout"`         // HTTP超时

	// 回滚配置
	AutoRollback     bool          `json:"auto_rollback"`        // 自动回滚
	RollbackThreshold float64      `json:"rollback_threshold"`   // 回滚阈值（失败率）
}

// DefaultConfig 返回高性能默认配置
func DefaultConfig() *Config {
	return &Config{
		DockerRegistry:    "https://registry.hub.docker.com",
		ImageName:         "calciumion/new-api-horizon",
		CurrentVersion:    "latest",
		GradualSteps:      []int{10, 25, 50, 100},
		StepDelay:         DefaultGradualStepDelay,
		HealthCheckPath:   "/health",
		HealthTimeout:     DefaultHealthCheckTimeout,
		HealthRetries:     DefaultHealthCheckRetries,
		CronExpression:    DefaultCheckInterval,
		EnableAutoUpdate:  true,
		MaxConcurrent:     DefaultMaxConcurrentUpdates,
		UpdateTimeout:     DefaultUpdateTimeout,
		RollbackTimeout:   DefaultRollbackTimeout,
		HTTPTimeout:       DefaultHTTPTimeout,
		AutoRollback:      true,
		RollbackThreshold: 0.2, // 20%失败率触发回滚
	}
}

// Updater 自动更新器
type Updater struct {
	config    *Config
	logger    *zap.Logger
	cron      *cron.Cron
	client    *http.Client
	mu        sync.RWMutex
	isUpdating bool

	// 实例管理
	instances []string // 所有实例列表
}

// NewUpdater 创建新的更新器
func NewUpdater(config *Config, logger *zap.Logger) *Updater {
	if config == nil {
		config = DefaultConfig()
	}

	if logger == nil {
		logger, _ = zap.NewProduction()
	}

	return &Updater{
		config: config,
		logger: logger,
		cron:   cron.New(cron.WithSeconds()),
		client: &http.Client{
			Timeout: config.HTTPTimeout,
			Transport: &http.Transport{
				MaxIdleConns:        1000,
				MaxIdleConnsPerHost: 100,
				IdleConnTimeout:     90 * time.Second,
				DisableCompression:  false,
				DisableKeepAlives:   false,
			},
		},
		instances: []string{},
	}
}

// Start 启动更新器
func (u *Updater) Start() error {
	if !u.config.EnableAutoUpdate {
		u.logger.Info("自动更新已禁用")
		return nil
	}

	// 添加定时任务
	_, err := u.cron.AddFunc(u.config.CronExpression, func() {
		ctx, cancel := context.WithTimeout(context.Background(), u.config.UpdateTimeout)
		defer cancel()

		if err := u.CheckAndUpdate(ctx); err != nil {
			u.logger.Error("自动更新失败", zap.Error(err))
		}
	})

	if err != nil {
		return fmt.Errorf("添加定时任务失败: %w", err)
	}

	u.cron.Start()
	u.logger.Info("更新器已启动", zap.String("cron", u.config.CronExpression))

	return nil
}

// Stop 停止更新器
func (u *Updater) Stop() {
	if u.cron != nil {
		u.cron.Stop()
	}
	u.logger.Info("更新器已停止")
}

// CheckAndUpdate 检查并更新
func (u *Updater) CheckAndUpdate(ctx context.Context) error {
	u.mu.Lock()
	if u.isUpdating {
		u.mu.Unlock()
		return fmt.Errorf("更新正在进行中")
	}
	u.isUpdating = true
	u.mu.Unlock()

	defer func() {
		u.mu.Lock()
		u.isUpdating = false
		u.mu.Unlock()
	}()

	// 1. 检查最新版本
	latestVersion, err := u.GetLatestVersion(ctx)
	if err != nil {
		return fmt.Errorf("获取最新版本失败: %w", err)
	}

	u.logger.Info("版本检查",
		zap.String("current", u.config.CurrentVersion),
		zap.String("latest", latestVersion))

	// 2. 比较版本
	if latestVersion == u.config.CurrentVersion {
		u.logger.Info("已是最新版本")
		return nil
	}

	// 3. 执行灰度更新
	if err := u.GradualUpdate(ctx, latestVersion); err != nil {
		u.logger.Error("灰度更新失败", zap.Error(err))

		// 自动回滚
		if u.config.AutoRollback {
			if rollbackErr := u.Rollback(ctx); rollbackErr != nil {
				u.logger.Error("回滚失败", zap.Error(rollbackErr))
				return fmt.Errorf("更新和回滚均失败: update=%w, rollback=%w", err, rollbackErr)
			}
			u.logger.Info("已自动回滚到前一版本")
		}

		return err
	}

	// 4. 更新成功，保存新版本
	u.config.CurrentVersion = latestVersion
	u.logger.Info("更新完成", zap.String("version", latestVersion))

	return nil
}

// GetLatestVersion 从Docker Hub获取最新版本
func (u *Updater) GetLatestVersion(ctx context.Context) (string, error) {
	// 解析镜像名称
	parts := strings.Split(u.config.ImageName, "/")
	var namespace, repo string

	if len(parts) == 2 {
		namespace = parts[0]
		repo = parts[1]
	} else {
		namespace = "library"
		repo = u.config.ImageName
	}

	// Docker Hub API v2
	url := fmt.Sprintf("%s/v2/repositories/%s/%s/tags?page_size=100",
		u.config.DockerRegistry, namespace, repo)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}

	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("Docker Hub API返回错误: %d, %s", resp.StatusCode, string(body))
	}

	var result struct {
		Results []struct {
			Name        string    `json:"name"`
			LastUpdated time.Time `json:"last_updated"`
		} `json:"results"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}

	if len(result.Results) == 0 {
		return "", fmt.Errorf("未找到任何标签")
	}

	// 返回最新的标签（按时间排序）
	latest := result.Results[0]
	for _, tag := range result.Results {
		if tag.LastUpdated.After(latest.LastUpdated) {
			latest = tag
		}
	}

	return latest.Name, nil
}

// GradualUpdate 灰度更新
func (u *Updater) GradualUpdate(ctx context.Context, newVersion string) error {
	u.logger.Info("开始灰度更新",
		zap.String("version", newVersion),
		zap.Ints("steps", u.config.GradualSteps))

	// 获取所有实例
	instances, err := u.GetInstances(ctx)
	if err != nil {
		return fmt.Errorf("获取实例列表失败: %w", err)
	}

	if len(instances) == 0 {
		return fmt.Errorf("没有可用实例")
	}

	u.instances = instances
	totalInstances := len(instances)

	// 按灰度步骤更新
	for stepIdx, percentage := range u.config.GradualSteps {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		targetCount := (totalInstances * percentage) / 100
		if targetCount == 0 {
			targetCount = 1
		}

		u.logger.Info("灰度步骤",
			zap.Int("step", stepIdx+1),
			zap.Int("percentage", percentage),
			zap.Int("target_count", targetCount))

		// 更新指定数量的实例
		updatedCount := 0
		var updateErrors []error

		for i := 0; i < targetCount && i < len(instances); i++ {
			instance := instances[i]

			if err := u.UpdateInstance(ctx, instance, newVersion); err != nil {
				u.logger.Error("更新实例失败",
					zap.String("instance", instance),
					zap.Error(err))
				updateErrors = append(updateErrors, err)
				continue
			}

			updatedCount++
		}

		// 检查失败率
		failureRate := float64(len(updateErrors)) / float64(targetCount)
		if failureRate > u.config.RollbackThreshold {
			return fmt.Errorf("失败率过高: %.2f%%, 阈值: %.2f%%",
				failureRate*100, u.config.RollbackThreshold*100)
		}

		// 健康检查
		if err := u.HealthCheck(ctx, instances[:targetCount]); err != nil {
			return fmt.Errorf("健康检查失败: %w", err)
		}

		u.logger.Info("灰度步骤完成",
			zap.Int("updated", updatedCount),
			zap.Int("failed", len(updateErrors)))

		// 最后一步不需要延迟
		if stepIdx < len(u.config.GradualSteps)-1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(u.config.StepDelay):
			}
		}
	}

	return nil
}

// UpdateInstance 更新单个实例
func (u *Updater) UpdateInstance(ctx context.Context, instance string, version string) error {
	imageName := fmt.Sprintf("%s:%s", u.config.ImageName, version)

	// 拉取新镜像
	pullCmd := exec.CommandContext(ctx, "docker", "pull", imageName)
	if output, err := pullCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("拉取镜像失败: %w, output: %s", err, string(output))
	}

	// 停止旧容器
	stopCmd := exec.CommandContext(ctx, "docker", "stop", instance)
	if output, err := stopCmd.CombinedOutput(); err != nil {
		u.logger.Warn("停止容器失败", zap.String("output", string(output)))
	}

	// 移除旧容器
	rmCmd := exec.CommandContext(ctx, "docker", "rm", instance)
	if output, err := rmCmd.CombinedOutput(); err != nil {
		u.logger.Warn("移除容器失败", zap.String("output", string(output)))
	}

	// 启动新容器
	runCmd := exec.CommandContext(ctx, "docker", "run", "-d",
		"--name", instance,
		"--restart", "unless-stopped",
		"--memory", "8g",
		"--cpus", "4",
		"--network", "host",
		imageName)

	if output, err := runCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("启动容器失败: %w, output: %s", err, string(output))
	}

	u.logger.Info("实例更新成功",
		zap.String("instance", instance),
		zap.String("version", version))

	return nil
}

// HealthCheck 健康检查
func (u *Updater) HealthCheck(ctx context.Context, instances []string) error {
	u.logger.Info("开始健康检查", zap.Int("instances", len(instances)))

	var wg sync.WaitGroup
	errChan := make(chan error, len(instances))

	for _, instance := range instances {
		wg.Add(1)
		go func(inst string) {
			defer wg.Done()

			healthURL := fmt.Sprintf("%s%s", u.config.HealthCheckURL, u.config.HealthCheckPath)

			for retry := 0; retry < u.config.HealthRetries; retry++ {
				req, err := http.NewRequestWithContext(ctx, "GET", healthURL, nil)
				if err != nil {
					continue
				}

				resp, err := u.client.Do(req)
				if err != nil {
					time.Sleep(time.Second)
					continue
				}
				resp.Body.Close()

				if resp.StatusCode == http.StatusOK {
					return // 健康检查通过
				}

				time.Sleep(time.Second)
			}

			errChan <- fmt.Errorf("实例 %s 健康检查失败", inst)
		}(instance)
	}

	wg.Wait()
	close(errChan)

	var errors []error
	for err := range errChan {
		errors = append(errors, err)
	}

	if len(errors) > 0 {
		return fmt.Errorf("健康检查失败: %d/%d 实例不健康", len(errors), len(instances))
	}

	u.logger.Info("健康检查通过", zap.Int("instances", len(instances)))
	return nil
}

// Rollback 回滚到前一版本
func (u *Updater) Rollback(ctx context.Context) error {
	u.logger.Info("开始回滚")

	rollbackCtx, cancel := context.WithTimeout(ctx, u.config.RollbackTimeout)
	defer cancel()

	// 获取前一个版本
	previousVersion := u.getPreviousVersion()
	if previousVersion == "" {
		return fmt.Errorf("无法确定前一版本")
	}

	// 回滚所有实例
	for _, instance := range u.instances {
		if err := u.UpdateInstance(rollbackCtx, instance, previousVersion); err != nil {
			u.logger.Error("回滚实例失败",
				zap.String("instance", instance),
				zap.Error(err))
			continue
		}
	}

	// 健康检查
	if err := u.HealthCheck(rollbackCtx, u.instances); err != nil {
		return fmt.Errorf("回滚后健康检查失败: %w", err)
	}

	u.logger.Info("回滚完成", zap.String("version", previousVersion))
	return nil
}

// GetInstances 获取所有实例
func (u *Updater) GetInstances(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "docker", "ps",
		"--filter", fmt.Sprintf("ancestor=%s", u.config.ImageName),
		"--format", "{{.Names}}")

	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("获取容器列表失败: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	var instances []string

	for _, line := range lines {
		if line != "" {
			instances = append(instances, line)
		}
	}

	return instances, nil
}

// getPreviousVersion 获取前一个版本（简化实现）
func (u *Updater) getPreviousVersion() string {
	// 这里应该从配置或数据库中获取版本历史
	// 简化实现：假设有一个备份版本
	return u.config.CurrentVersion
}

// SetInstances 设置实例列表（用于测试）
func (u *Updater) SetInstances(instances []string) {
	u.instances = instances
}

// LoadConfigFromEnv 从环境变量加载配置
func LoadConfigFromEnv() *Config {
	config := DefaultConfig()

	if v := os.Getenv("DOCKER_REGISTRY"); v != "" {
		config.DockerRegistry = v
	}
	if v := os.Getenv("IMAGE_NAME"); v != "" {
		config.ImageName = v
	}
	if v := os.Getenv("CURRENT_VERSION"); v != "" {
		config.CurrentVersion = v
	}
	if v := os.Getenv("HEALTH_CHECK_URL"); v != "" {
		config.HealthCheckURL = v
	}
	if v := os.Getenv("HEALTH_CHECK_PATH"); v != "" {
		config.HealthCheckPath = v
	}
	if v := os.Getenv("CRON_EXPRESSION"); v != "" {
		config.CronExpression = v
	} else if v := os.Getenv("AUTO_UPDATE_CRON"); v != "" {
		config.CronExpression = v
	}
	if v := os.Getenv("ENABLE_AUTO_UPDATE"); v == "true" {
		config.EnableAutoUpdate = true
	} else if v == "false" {
		config.EnableAutoUpdate = false
	}
	if v := os.Getenv("AUTO_ROLLBACK"); v == "true" {
		config.AutoRollback = true
	} else if v == "false" {
		config.AutoRollback = false
	}

	return config
}
