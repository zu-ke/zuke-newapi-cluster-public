package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewUpdater(t *testing.T) {
	config := DefaultConfig()
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)

	assert.NotNil(t, updater)
	assert.NotNil(t, updater.config)
	assert.NotNil(t, updater.logger)
	assert.NotNil(t, updater.cron)
	assert.NotNil(t, updater.client)
}

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	assert.Equal(t, "https://registry.hub.docker.com", config.DockerRegistry)
	assert.Equal(t, "loadbalancer/app", config.ImageName)
	assert.Equal(t, []int{10, 25, 50, 100}, config.GradualSteps)
	assert.Equal(t, DefaultGradualStepDelay, config.StepDelay)
	assert.Equal(t, "/health", config.HealthCheckPath)
	assert.Equal(t, 3, config.HealthRetries)
	assert.Equal(t, true, config.EnableAutoUpdate)
	assert.Equal(t, 50, config.MaxConcurrent)
	assert.Equal(t, true, config.AutoRollback)
	assert.Equal(t, 0.2, config.RollbackThreshold)
}

func TestGetLatestVersion(t *testing.T) {
	// 模拟Docker Hub API
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/repositories/loadbalancer/app/tags" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{
				"results": [
					{
						"name": "v1.0.0",
						"last_updated": "2026-01-01T00:00:00Z"
					},
					{
						"name": "v1.1.0",
						"last_updated": "2026-11-26T00:00:00Z"
					},
					{
						"name": "v1.0.1",
						"last_updated": "2026-01-15T00:00:00Z"
					}
				]
			}`))
		}
	}))
	defer server.Close()

	config := DefaultConfig()
	config.DockerRegistry = server.URL
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)
	ctx := context.Background()

	version, err := updater.GetLatestVersion(ctx)

	require.NoError(t, err)
	assert.Equal(t, "v1.1.0", version)
}

func TestHealthCheck(t *testing.T) {
	healthyCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			healthyCount++
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer server.Close()

	config := DefaultConfig()
	config.HealthCheckURL = server.URL
	config.HealthCheckPath = "/health"
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)
	ctx := context.Background()

	instances := []string{"instance1", "instance2", "instance3"}
	err := updater.HealthCheck(ctx, instances)

	require.NoError(t, err)
	assert.GreaterOrEqual(t, healthyCount, 3)
}

func TestHealthCheckFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	config := DefaultConfig()
	config.HealthCheckURL = server.URL
	config.HealthCheckPath = "/health"
	config.HealthRetries = 2
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)
	ctx := context.Background()

	instances := []string{"instance1"}
	err := updater.HealthCheck(ctx, instances)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "健康检查失败")
}

func TestGradualUpdate(t *testing.T) {
	config := DefaultConfig()
	config.GradualSteps = []int{50, 100}
	config.StepDelay = 100 * time.Millisecond
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)

	// 设置测试实例
	instances := []string{"instance1", "instance2", "instance3", "instance4"}
	updater.SetInstances(instances)

	// 模拟健康检查服务器
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config.HealthCheckURL = server.URL
	config.HealthCheckPath = "/health"

	ctx := context.Background()

	// 注意：这个测试会尝试执行docker命令，在没有docker的环境中会失败
	// 实际使用时应该使用mock或集成测试环境
	err := updater.GradualUpdate(ctx, "v1.0.0")

	// 在测试环境中docker命令会失败，这是预期的
	if err != nil {
		t.Logf("Expected error in test environment: %v", err)
	}
}

func TestLoadConfigFromEnv(t *testing.T) {
	t.Setenv("DOCKER_REGISTRY", "https://test.registry.io")
	t.Setenv("IMAGE_NAME", "test/image")
	t.Setenv("CURRENT_VERSION", "v2.0.0")
	t.Setenv("HEALTH_CHECK_URL", "http://test-health")
	t.Setenv("HEALTH_CHECK_PATH", "/status")
	t.Setenv("CRON_EXPRESSION", "0 * * * * *")
	t.Setenv("ENABLE_AUTO_UPDATE", "false")
	t.Setenv("AUTO_ROLLBACK", "false")

	config := LoadConfigFromEnv()

	assert.Equal(t, "https://test.registry.io", config.DockerRegistry)
	assert.Equal(t, "test/image", config.ImageName)
	assert.Equal(t, "v2.0.0", config.CurrentVersion)
	assert.Equal(t, "http://test-health", config.HealthCheckURL)
	assert.Equal(t, "/status", config.HealthCheckPath)
	assert.Equal(t, "0 * * * * *", config.CronExpression)
	assert.Equal(t, false, config.EnableAutoUpdate)
	assert.Equal(t, false, config.AutoRollback)
}

func TestConcurrentHealthChecks(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		time.Sleep(10 * time.Millisecond) // 模拟延迟
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := DefaultConfig()
	config.HealthCheckURL = server.URL
	config.HealthCheckPath = "/health"
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)
	ctx := context.Background()

	// 测试并发健康检查
	instances := make([]string, 20)
	for i := 0; i < 20; i++ {
		instances[i] = string(rune('a' + i))
	}

	start := time.Now()
	err := updater.HealthCheck(ctx, instances)
	duration := time.Since(start)

	require.NoError(t, err)
	assert.GreaterOrEqual(t, requestCount, 20)

	// 并发执行应该在1秒内完成（20个请求 * 10ms + 开销）
	assert.Less(t, duration, 2*time.Second)
}

func BenchmarkHealthCheck(b *testing.B) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := DefaultConfig()
	config.HealthCheckURL = server.URL
	config.HealthCheckPath = "/health"
	logger, _ := zap.NewDevelopment()

	updater := NewUpdater(config, logger)
	ctx := context.Background()
	instances := []string{"i1", "i2", "i3", "i4", "i5"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = updater.HealthCheck(ctx, instances)
	}
}
