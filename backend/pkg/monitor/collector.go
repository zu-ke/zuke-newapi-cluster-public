package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"os/exec"

	"golang.org/x/crypto/ssh"
)

// 环境变量配置（高性能默认值）
var (
	// 采集间隔配置
	CollectInterval = getEnvAsDuration("MONITOR_COLLECT_INTERVAL", 5*time.Second)

	// SSH 连接池配置
	SSHMaxConnections    = getEnvAsInt("MONITOR_SSH_MAX_CONNECTIONS", 100)
	SSHConnectionTimeout = getEnvAsDuration("MONITOR_SSH_CONNECTION_TIMEOUT", 10*time.Second)
	SSHCommandTimeout    = getEnvAsDuration("MONITOR_SSH_COMMAND_TIMEOUT", 5*time.Second)
	SSHKeepaliveInterval = getEnvAsDuration("MONITOR_SSH_KEEPALIVE_INTERVAL", 30*time.Second)
	SSHMaxRetries        = getEnvAsInt("MONITOR_SSH_MAX_RETRIES", 3)
	SSHRetryDelay        = getEnvAsDuration("MONITOR_SSH_RETRY_DELAY", 1*time.Second)

	// Docker 配置
	DockerAPIVersion     = getEnv("MONITOR_DOCKER_API_VERSION", "1.41")
	DockerHost           = getEnv("MONITOR_DOCKER_HOST", "unix:///var/run/docker.sock")
	DockerRequestTimeout = getEnvAsDuration("MONITOR_DOCKER_REQUEST_TIMEOUT", 10*time.Second)
	DockerMaxConcurrent  = getEnvAsInt("MONITOR_DOCKER_MAX_CONCURRENT", 50)

	// HTTP 客户端配置
	HTTPMaxIdleConns        = getEnvAsInt("MONITOR_HTTP_MAX_IDLE_CONNS", 200)
	HTTPMaxIdleConnsPerHost = getEnvAsInt("MONITOR_HTTP_MAX_IDLE_CONNS_PER_HOST", 100)
	HTTPIdleConnTimeout     = getEnvAsDuration("MONITOR_HTTP_IDLE_CONN_TIMEOUT", 90*time.Second)
	HTTPRequestTimeout      = getEnvAsDuration("MONITOR_HTTP_REQUEST_TIMEOUT", 10*time.Second)
	HTTPMaxRetries          = getEnvAsInt("MONITOR_HTTP_MAX_RETRIES", 3)
	HTTPRetryDelay          = getEnvAsDuration("MONITOR_HTTP_RETRY_DELAY", 500*time.Millisecond)

	// 缓冲区配置
	MetricsBufferSize    = getEnvAsInt("MONITOR_METRICS_BUFFER_SIZE", 10000)
	WorkerPoolSize       = getEnvAsInt("MONITOR_WORKER_POOL_SIZE", 100)
	BatchSize            = getEnvAsInt("MONITOR_BATCH_SIZE", 100)
	BatchFlushInterval   = getEnvAsDuration("MONITOR_BATCH_FLUSH_INTERVAL", 1*time.Second)
	ChannelBufferSize    = getEnvAsInt("MONITOR_CHANNEL_BUFFER_SIZE", 1000)

	// 性能优化配置
	EnableParallelCollect = getEnvAsBool("MONITOR_ENABLE_PARALLEL_COLLECT", true)
	EnableMetricsCache    = getEnvAsBool("MONITOR_ENABLE_METRICS_CACHE", true)
	MetricsCacheTTL       = getEnvAsDuration("MONITOR_METRICS_CACHE_TTL", 2*time.Second)
	EnableCompression     = getEnvAsBool("MONITOR_ENABLE_COMPRESSION", true)
	EnablePipelining      = getEnvAsBool("MONITOR_ENABLE_PIPELINING", true)

	// 资源限制配置
	MaxCPUSampleRate     = getEnvAsInt("MONITOR_MAX_CPU_SAMPLE_RATE", 100)
	MaxMemorySampleRate  = getEnvAsInt("MONITOR_MAX_MEMORY_SAMPLE_RATE", 100)
	MaxNetworkSampleRate = getEnvAsInt("MONITOR_MAX_NETWORK_SAMPLE_RATE", 100)
	MaxDiskSampleRate    = getEnvAsInt("MONITOR_MAX_DISK_SAMPLE_RATE", 100)
)

// Metrics 指标数据结构
type Metrics struct {
	Timestamp      time.Time              `json:"timestamp"`
	Source         string                 `json:"source"`
	SourceType     string                 `json:"source_type"` // ssh, docker, http
	CPU            *CPUMetrics            `json:"cpu,omitempty"`
	Memory         *MemoryMetrics         `json:"memory,omitempty"`
	Network        *NetworkMetrics        `json:"network,omitempty"`
	Disk           *DiskMetrics           `json:"disk,omitempty"`
	Container      *ContainerMetrics      `json:"container,omitempty"`
	Application    *ApplicationMetrics    `json:"application,omitempty"`
	CustomMetrics  map[string]interface{} `json:"custom_metrics,omitempty"`
}

type CPUMetrics struct {
	UsagePercent float64            `json:"usage_percent"`
	UserPercent  float64            `json:"user_percent"`
	SystemPercent float64           `json:"system_percent"`
	IdlePercent  float64            `json:"idle_percent"`
	CoreCount    int                `json:"core_count"`
	PerCore      []float64          `json:"per_core,omitempty"`
	LoadAverage  map[string]float64 `json:"load_average,omitempty"` // 1min, 5min, 15min
}

type MemoryMetrics struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	FreeBytes      uint64  `json:"free_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsagePercent   float64 `json:"usage_percent"`
	SwapTotal      uint64  `json:"swap_total"`
	SwapUsed       uint64  `json:"swap_used"`
	SwapFree       uint64  `json:"swap_free"`
}

type NetworkMetrics struct {
	Interfaces map[string]*NetworkInterface `json:"interfaces"`
	TotalRxBytes uint64                     `json:"total_rx_bytes"`
	TotalTxBytes uint64                     `json:"total_tx_bytes"`
	TotalRxPackets uint64                   `json:"total_rx_packets"`
	TotalTxPackets uint64                   `json:"total_tx_packets"`
}

type NetworkInterface struct {
	Name       string `json:"name"`
	RxBytes    uint64 `json:"rx_bytes"`
	TxBytes    uint64 `json:"tx_bytes"`
	RxPackets  uint64 `json:"rx_packets"`
	TxPackets  uint64 `json:"tx_packets"`
	RxErrors   uint64 `json:"rx_errors"`
	TxErrors   uint64 `json:"tx_errors"`
	RxDropped  uint64 `json:"rx_dropped"`
	TxDropped  uint64 `json:"tx_dropped"`
}

type DiskMetrics struct {
	Partitions map[string]*DiskPartition `json:"partitions"`
	TotalBytes uint64                    `json:"total_bytes"`
	UsedBytes  uint64                    `json:"used_bytes"`
	FreeBytes  uint64                    `json:"free_bytes"`
}

type DiskPartition struct {
	Mountpoint   string  `json:"mountpoint"`
	TotalBytes   uint64  `json:"total_bytes"`
	UsedBytes    uint64  `json:"used_bytes"`
	FreeBytes    uint64  `json:"free_bytes"`
	UsagePercent float64 `json:"usage_percent"`
}

type ContainerMetrics struct {
	ContainerID   string  `json:"container_id"`
	ContainerName string  `json:"container_name"`
	CPUPercent    float64 `json:"cpu_percent"`
	MemoryUsage   uint64  `json:"memory_usage"`
	MemoryLimit   uint64  `json:"memory_limit"`
	MemoryPercent float64 `json:"memory_percent"`
	NetworkRxBytes uint64 `json:"network_rx_bytes"`
	NetworkTxBytes uint64 `json:"network_tx_bytes"`
	BlockRead     uint64  `json:"block_read"`
	BlockWrite    uint64  `json:"block_write"`
	PIDs          uint64  `json:"pids"`
}

type ApplicationMetrics struct {
	Endpoint      string                 `json:"endpoint"`
	ResponseTime  time.Duration          `json:"response_time"`
	StatusCode    int                    `json:"status_code"`
	CustomMetrics map[string]interface{} `json:"custom_metrics,omitempty"`
}

// Collector 采集器
type Collector struct {
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup

	// SSH 连接池
	sshPool       *SSHConnectionPool
	sshTargets    []SSHTarget

	// Docker CLI 是否可用（通过 docker stats 采集容器指标）
	dockerEnabled bool

	// HTTP 客户端
	httpClient    *http.Client
	httpEndpoints []string

	// 指标输出通道
	metricsChan   chan *Metrics

	// 性能优化
	metricsCache  *sync.Map
	workerPool    chan struct{}
	batchBuffer   []*Metrics
	batchMutex    sync.Mutex
	lastFlush     time.Time
}

type SSHTarget struct {
	Host     string
	Port     int
	User     string
	Password string
	KeyPath  string
}

// NewCollector 创建采集器
func NewCollector(sshTargets []SSHTarget, httpEndpoints []string) (*Collector, error) {
	ctx, cancel := context.WithCancel(context.Background())

	// 创建高性能 HTTP 客户端
	httpClient := &http.Client{
		Timeout: HTTPRequestTimeout,
		Transport: &http.Transport{
			MaxIdleConns:        HTTPMaxIdleConns,
			MaxIdleConnsPerHost: HTTPMaxIdleConnsPerHost,
			IdleConnTimeout:     HTTPIdleConnTimeout,
			DisableCompression:  !EnableCompression,
			DisableKeepAlives:   false,
			MaxConnsPerHost:     HTTPMaxIdleConnsPerHost,
		},
	}

	// 探测本机 Docker CLI 是否可用
	dockerEnabled := false
	if DockerHost != "" {
		if _, lookErr := exec.LookPath("docker"); lookErr == nil {
			dockerEnabled = true
		}
	}

	collector := &Collector{
		ctx:           ctx,
		cancel:        cancel,
		sshTargets:    sshTargets,
		httpEndpoints: httpEndpoints,
		dockerEnabled: dockerEnabled,
		httpClient:    httpClient,
		metricsChan:   make(chan *Metrics, ChannelBufferSize),
		metricsCache:  &sync.Map{},
		workerPool:    make(chan struct{}, WorkerPoolSize),
		batchBuffer:   make([]*Metrics, 0, BatchSize),
		lastFlush:     time.Now(),
	}

	// 创建 SSH 连接池
	if len(sshTargets) > 0 {
		collector.sshPool = NewSSHConnectionPool(SSHMaxConnections)
	}

	return collector, nil
}

// Start 启动采集
func (c *Collector) Start() error {
	ticker := time.NewTicker(CollectInterval)
	defer ticker.Stop()

	// 启动批量刷新协程
	c.wg.Add(1)
	go c.batchFlusher()

	for {
		select {
		case <-c.ctx.Done():
			return nil
		case <-ticker.C:
			if EnableParallelCollect {
				c.collectParallel()
			} else {
				c.collectSequential()
			}
		}
	}
}

// Stop 停止采集
func (c *Collector) Stop() {
	c.cancel()
	c.wg.Wait()

	if c.sshPool != nil {
		c.sshPool.Close()
	}

	close(c.metricsChan)
}

// GetMetricsChan 获取指标通道
func (c *Collector) GetMetricsChan() <-chan *Metrics {
	return c.metricsChan
}

// collectParallel 并行采集
func (c *Collector) collectParallel() {
	var wg sync.WaitGroup

	// SSH 采集
	for _, target := range c.sshTargets {
		wg.Add(1)
		go func(t SSHTarget) {
			defer wg.Done()
			c.workerPool <- struct{}{}
			defer func() { <-c.workerPool }()

			if metrics, err := c.collectSSH(t); err == nil {
				c.sendMetrics(metrics)
			}
		}(target)
	}

	// Docker 采集
	if c.dockerEnabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.workerPool <- struct{}{}
			defer func() { <-c.workerPool }()

			metricsList, _ := c.collectDocker()
			for _, metrics := range metricsList {
				c.sendMetrics(metrics)
			}
		}()
	}

	// HTTP 采集
	for _, endpoint := range c.httpEndpoints {
		wg.Add(1)
		go func(ep string) {
			defer wg.Done()
			c.workerPool <- struct{}{}
			defer func() { <-c.workerPool }()

			if metrics, err := c.collectHTTP(ep); err == nil {
				c.sendMetrics(metrics)
			}
		}(endpoint)
	}

	wg.Wait()
}

// collectSequential 顺序采集
func (c *Collector) collectSequential() {
	// SSH 采集
	for _, target := range c.sshTargets {
		if metrics, err := c.collectSSH(target); err == nil {
			c.sendMetrics(metrics)
		}
	}

	// Docker 采集
	if c.dockerEnabled {
		metricsList, _ := c.collectDocker()
		for _, metrics := range metricsList {
			c.sendMetrics(metrics)
		}
	}

	// HTTP 采集
	for _, endpoint := range c.httpEndpoints {
		if metrics, err := c.collectHTTP(endpoint); err == nil {
			c.sendMetrics(metrics)
		}
	}
}

// collectSSH 通过 SSH 采集服务器指标
func (c *Collector) collectSSH(target SSHTarget) (*Metrics, error) {
	cacheKey := fmt.Sprintf("ssh:%s:%d", target.Host, target.Port)

	// 检查缓存
	if EnableMetricsCache {
		if cached, ok := c.metricsCache.Load(cacheKey); ok {
			cachedMetrics := cached.(*cachedMetrics)
			if time.Since(cachedMetrics.timestamp) < MetricsCacheTTL {
				return cachedMetrics.metrics, nil
			}
		}
	}

	conn, err := c.sshPool.Get(target)
	if err != nil {
		return nil, err
	}
	defer c.sshPool.Put(target, conn)

	metrics := &Metrics{
		Timestamp:  time.Now(),
		Source:     fmt.Sprintf("%s:%d", target.Host, target.Port),
		SourceType: "ssh",
	}

	// 并行执行多个命令
	var wg sync.WaitGroup

	// CPU 指标
	wg.Add(1)
	go func() {
		defer wg.Done()
		if cpu, err := c.collectSSHCPU(conn); err == nil {
			metrics.CPU = cpu
		}
	}()

	// 内存指标
	wg.Add(1)
	go func() {
		defer wg.Done()
		if mem, err := c.collectSSHMemory(conn); err == nil {
			metrics.Memory = mem
		}
	}()

	// 网络指标
	wg.Add(1)
	go func() {
		defer wg.Done()
		if net, err := c.collectSSHNetwork(conn); err == nil {
			metrics.Network = net
		}
	}()

	// 磁盘指标
	wg.Add(1)
	go func() {
		defer wg.Done()
		if disk, err := c.collectSSHDisk(conn); err == nil {
			metrics.Disk = disk
		}
	}()

	wg.Wait()

	// 更新缓存
	if EnableMetricsCache {
		c.metricsCache.Store(cacheKey, &cachedMetrics{
			metrics:   metrics,
			timestamp: time.Now(),
		})
	}

	return metrics, nil
}

// collectSSHCPU 采集 CPU 指标
func (c *Collector) collectSSHCPU(conn *ssh.Client) (*CPUMetrics, error) {
	session, err := conn.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	// 使用 top 命令获取 CPU 使用率
	output, err := session.CombinedOutput("top -bn2 -d 0.1 | grep 'Cpu(s)' | tail -n 1 | awk '{print $2,$4,$6,$8}' && nproc && cat /proc/loadavg")
	if err != nil {
		return nil, err
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 2 {
		return nil, fmt.Errorf("invalid CPU output")
	}

	fields := strings.Fields(lines[0])
	if len(fields) < 4 {
		return nil, fmt.Errorf("invalid CPU fields")
	}

	user, _ := strconv.ParseFloat(strings.TrimSuffix(fields[0], "%us,"), 64)
	system, _ := strconv.ParseFloat(strings.TrimSuffix(fields[1], "%sy,"), 64)
	idle, _ := strconv.ParseFloat(strings.TrimSuffix(fields[2], "%id,"), 64)
	coreCount, _ := strconv.Atoi(strings.TrimSpace(lines[1]))

	loadFields := strings.Fields(lines[2])
	load1, _ := strconv.ParseFloat(loadFields[0], 64)
	load5, _ := strconv.ParseFloat(loadFields[1], 64)
	load15, _ := strconv.ParseFloat(loadFields[2], 64)

	return &CPUMetrics{
		UsagePercent:  100 - idle,
		UserPercent:   user,
		SystemPercent: system,
		IdlePercent:   idle,
		CoreCount:     coreCount,
		LoadAverage: map[string]float64{
			"1min":  load1,
			"5min":  load5,
			"15min": load15,
		},
	}, nil
}

// collectSSHMemory 采集内存指标
func (c *Collector) collectSSHMemory(conn *ssh.Client) (*MemoryMetrics, error) {
	session, err := conn.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	output, err := session.CombinedOutput("free -b | grep -E 'Mem|Swap'")
	if err != nil {
		return nil, err
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 2 {
		return nil, fmt.Errorf("invalid memory output")
	}

	memFields := strings.Fields(lines[0])
	total, _ := strconv.ParseUint(memFields[1], 10, 64)
	used, _ := strconv.ParseUint(memFields[2], 10, 64)
	free, _ := strconv.ParseUint(memFields[3], 10, 64)
	available, _ := strconv.ParseUint(memFields[6], 10, 64)

	var swapTotal, swapUsed, swapFree uint64
	if len(lines) > 1 {
		swapFields := strings.Fields(lines[1])
		if len(swapFields) >= 4 {
			swapTotal, _ = strconv.ParseUint(swapFields[1], 10, 64)
			swapUsed, _ = strconv.ParseUint(swapFields[2], 10, 64)
			swapFree, _ = strconv.ParseUint(swapFields[3], 10, 64)
		}
	}

	return &MemoryMetrics{
		TotalBytes:     total,
		UsedBytes:      used,
		FreeBytes:      free,
		AvailableBytes: available,
		UsagePercent:   float64(used) / float64(total) * 100,
		SwapTotal:      swapTotal,
		SwapUsed:       swapUsed,
		SwapFree:       swapFree,
	}, nil
}

// collectSSHNetwork 采集网络指标
func (c *Collector) collectSSHNetwork(conn *ssh.Client) (*NetworkMetrics, error) {
	session, err := conn.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	output, err := session.CombinedOutput("cat /proc/net/dev | tail -n +3")
	if err != nil {
		return nil, err
	}

	interfaces := make(map[string]*NetworkInterface)
	var totalRx, totalTx, totalRxPkts, totalTxPkts uint64

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 17 {
			continue
		}

		name := strings.TrimSuffix(fields[0], ":")
		if name == "lo" {
			continue
		}

		rxBytes, _ := strconv.ParseUint(fields[1], 10, 64)
		rxPackets, _ := strconv.ParseUint(fields[2], 10, 64)
		rxErrors, _ := strconv.ParseUint(fields[3], 10, 64)
		rxDropped, _ := strconv.ParseUint(fields[4], 10, 64)
		txBytes, _ := strconv.ParseUint(fields[9], 10, 64)
		txPackets, _ := strconv.ParseUint(fields[10], 10, 64)
		txErrors, _ := strconv.ParseUint(fields[11], 10, 64)
		txDropped, _ := strconv.ParseUint(fields[12], 10, 64)

		interfaces[name] = &NetworkInterface{
			Name:      name,
			RxBytes:   rxBytes,
			TxBytes:   txBytes,
			RxPackets: rxPackets,
			TxPackets: txPackets,
			RxErrors:  rxErrors,
			TxErrors:  txErrors,
			RxDropped: rxDropped,
			TxDropped: txDropped,
		}

		totalRx += rxBytes
		totalTx += txBytes
		totalRxPkts += rxPackets
		totalTxPkts += txPackets
	}

	return &NetworkMetrics{
		Interfaces:     interfaces,
		TotalRxBytes:   totalRx,
		TotalTxBytes:   totalTx,
		TotalRxPackets: totalRxPkts,
		TotalTxPackets: totalTxPkts,
	}, nil
}

// collectSSHDisk 采集磁盘指标
func (c *Collector) collectSSHDisk(conn *ssh.Client) (*DiskMetrics, error) {
	session, err := conn.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	output, err := session.CombinedOutput("df -B1 | tail -n +2")
	if err != nil {
		return nil, err
	}

	partitions := make(map[string]*DiskPartition)
	var totalBytes, usedBytes, freeBytes uint64

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}

		total, _ := strconv.ParseUint(fields[1], 10, 64)
		used, _ := strconv.ParseUint(fields[2], 10, 64)
		free, _ := strconv.ParseUint(fields[3], 10, 64)
		mountpoint := fields[5]

		partitions[mountpoint] = &DiskPartition{
			Mountpoint:   mountpoint,
			TotalBytes:   total,
			UsedBytes:    used,
			FreeBytes:    free,
			UsagePercent: float64(used) / float64(total) * 100,
		}

		totalBytes += total
		usedBytes += used
		freeBytes += free
	}

	return &DiskMetrics{
		Partitions: partitions,
		TotalBytes: totalBytes,
		UsedBytes:  usedBytes,
		FreeBytes:  freeBytes,
	}, nil
}

// collectDocker 采集本机容器指标（通过 docker stats CLI，避免 SDK 依赖）
func (c *Collector) collectDocker() ([]*Metrics, error) {
	ctx, cancel := context.WithTimeout(c.ctx, DockerRequestTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "docker", "stats", "--no-stream",
		"--format", "{{json .}}")
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	metricsList := make([]*Metrics, 0, 16)
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		var raw struct {
			Container   string `json:"Container"`
			Name        string `json:"Name"`
			ID          string `json:"ID"`
			CPUPerc     string `json:"CPUPerc"`
			MemUsage    string `json:"MemUsage"`
			MemPerc     string `json:"MemPerc"`
			NetIO       string `json:"NetIO"`
			BlockIO     string `json:"BlockIO"`
			PIDs        string `json:"PIDs"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}

		memUsage, memLimit := parsePair(raw.MemUsage)
		netRx, netTx := parsePair(raw.NetIO)
		blockRead, blockWrite := parsePair(raw.BlockIO)
		pids, _ := strconv.ParseUint(strings.TrimSpace(raw.PIDs), 10, 64)

		metricsList = append(metricsList, &Metrics{
			Timestamp:  time.Now(),
			Source:     raw.ID,
			SourceType: "docker",
			Container: &ContainerMetrics{
				ContainerID:    raw.ID,
				ContainerName:  raw.Name,
				CPUPercent:     parsePercent(raw.CPUPerc),
				MemoryUsage:    memUsage,
				MemoryLimit:    memLimit,
				MemoryPercent:  parsePercent(raw.MemPerc),
				NetworkRxBytes: netRx,
				NetworkTxBytes: netTx,
				BlockRead:      blockRead,
				BlockWrite:     blockWrite,
				PIDs:           pids,
			},
		})
	}

	return metricsList, nil
}

// parsePercent 解析 "12.34%" 形式
func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// parsePair 解析 "1.2GiB / 3.4GiB" 或 "1.2MB / 3.4MB"
func parsePair(s string) (uint64, uint64) {
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return 0, 0
	}
	return parseSize(parts[0]), parseSize(parts[1])
}

// parseSize 解析 docker 人类可读容量
func parseSize(s string) uint64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "0B" {
		return 0
	}

	units := []struct {
		suffix string
		mult   float64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1},
	}

	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			num := strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			v, err := strconv.ParseFloat(num, 64)
			if err != nil {
				return 0
			}
			return uint64(v * u.mult)
		}
	}
	return 0
}

// collectHTTP 通过 HTTP 采集应用指标
func (c *Collector) collectHTTP(endpoint string) (*Metrics, error) {
	cacheKey := fmt.Sprintf("http:%s", endpoint)

	// 检查缓存
	if EnableMetricsCache {
		if cached, ok := c.metricsCache.Load(cacheKey); ok {
			cachedMetrics := cached.(*cachedMetrics)
			if time.Since(cachedMetrics.timestamp) < MetricsCacheTTL {
				return cachedMetrics.metrics, nil
			}
		}
	}

	startTime := time.Now()

	var resp *http.Response
	var err error

	// 重试逻辑
	for i := 0; i < HTTPMaxRetries; i++ {
		ctx, cancel := context.WithTimeout(c.ctx, HTTPRequestTimeout)
		req, _ := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
		resp, err = c.httpClient.Do(req)
		cancel()

		if err == nil && resp.StatusCode == http.StatusOK {
			break
		}

		if resp != nil {
			resp.Body.Close()
		}

		if i < HTTPMaxRetries-1 {
			time.Sleep(HTTPRetryDelay)
		}
	}

	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	responseTime := time.Since(startTime)

	// 解析指标数据
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var customMetrics map[string]interface{}
	if err := json.Unmarshal(body, &customMetrics); err == nil {
		// JSON 格式
	} else {
		// Prometheus 格式或其他格式，简单存储原始数据
		customMetrics = map[string]interface{}{
			"raw": string(body),
		}
	}

	metrics := &Metrics{
		Timestamp:  time.Now(),
		Source:     endpoint,
		SourceType: "http",
		Application: &ApplicationMetrics{
			Endpoint:      endpoint,
			ResponseTime:  responseTime,
			StatusCode:    resp.StatusCode,
			CustomMetrics: customMetrics,
		},
	}

	// 更新缓存
	if EnableMetricsCache {
		c.metricsCache.Store(cacheKey, &cachedMetrics{
			metrics:   metrics,
			timestamp: time.Now(),
		})
	}

	return metrics, nil
}

// sendMetrics 发送指标（批量或实时）
func (c *Collector) sendMetrics(metrics *Metrics) {
	if BatchSize > 1 {
		c.batchMutex.Lock()
		c.batchBuffer = append(c.batchBuffer, metrics)
		shouldFlush := len(c.batchBuffer) >= BatchSize || time.Since(c.lastFlush) >= BatchFlushInterval
		c.batchMutex.Unlock()

		if shouldFlush {
			c.flushBatch()
		}
	} else {
		select {
		case c.metricsChan <- metrics:
		default:
			// 通道满，丢弃
		}
	}
}

// batchFlusher 批量刷新协程
func (c *Collector) batchFlusher() {
	defer c.wg.Done()
	ticker := time.NewTicker(BatchFlushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.ctx.Done():
			c.flushBatch()
			return
		case <-ticker.C:
			c.flushBatch()
		}
	}
}

// flushBatch 刷新批量缓冲区
func (c *Collector) flushBatch() {
	c.batchMutex.Lock()
	if len(c.batchBuffer) == 0 {
		c.batchMutex.Unlock()
		return
	}

	batch := c.batchBuffer
	c.batchBuffer = make([]*Metrics, 0, BatchSize)
	c.lastFlush = time.Now()
	c.batchMutex.Unlock()

	for _, metrics := range batch {
		select {
		case c.metricsChan <- metrics:
		default:
			// 通道满，丢弃
		}
	}
}

// cachedMetrics 缓存的指标
type cachedMetrics struct {
	metrics   *Metrics
	timestamp time.Time
}

// SSHConnectionPool SSH 连接池
type SSHConnectionPool struct {
	maxSize int
	pool    map[string][]*ssh.Client
	mu      sync.RWMutex
}

func NewSSHConnectionPool(maxSize int) *SSHConnectionPool {
	return &SSHConnectionPool{
		maxSize: maxSize,
		pool:    make(map[string][]*ssh.Client),
	}
}

func (p *SSHConnectionPool) Get(target SSHTarget) (*ssh.Client, error) {
	key := fmt.Sprintf("%s:%d@%s", target.User, target.Port, target.Host)

	p.mu.Lock()
	defer p.mu.Unlock()

	if conns, ok := p.pool[key]; ok && len(conns) > 0 {
		conn := conns[len(conns)-1]
		p.pool[key] = conns[:len(conns)-1]

		// 验证连接
		session, err := conn.NewSession()
		if err == nil {
			session.Close()
			return conn, nil
		}
		conn.Close()
	}

	// 创建新连接
	config := &ssh.ClientConfig{
		User:            target.User,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         SSHConnectionTimeout,
	}

	if target.Password != "" {
		config.Auth = append(config.Auth, ssh.Password(target.Password))
	}

	if target.KeyPath != "" {
		key, err := os.ReadFile(target.KeyPath)
		if err == nil {
			signer, err := ssh.ParsePrivateKey(key)
			if err == nil {
				config.Auth = append(config.Auth, ssh.PublicKeys(signer))
			}
		}
	}

	addr := fmt.Sprintf("%s:%d", target.Host, target.Port)
	conn, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

func (p *SSHConnectionPool) Put(target SSHTarget, conn *ssh.Client) {
	key := fmt.Sprintf("%s:%d@%s", target.User, target.Port, target.Host)

	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.pool[key]) < p.maxSize {
		p.pool[key] = append(p.pool[key], conn)
	} else {
		conn.Close()
	}
}

func (p *SSHConnectionPool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, conns := range p.pool {
		for _, conn := range conns {
			conn.Close()
		}
	}
	p.pool = make(map[string][]*ssh.Client)
}

// 环境变量辅助函数
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvAsInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
	}
	return defaultValue
}

func getEnvAsBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if boolVal, err := strconv.ParseBool(value); err == nil {
			return boolVal
		}
	}
	return defaultValue
}

func getEnvAsDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}
