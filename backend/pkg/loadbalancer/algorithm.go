package loadbalancer

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// 性能指标权重配置
const (
	WeightCPU         = 0.30 // CPU 权重 30%
	WeightMemory      = 0.20 // 内存权重 20%
	WeightConnections = 0.30 // 连接数权重 30%
	WeightLatency     = 0.20 // 延迟权重 20%
)

// 性能评分配置
const (
	// 性能评分更新间隔
	PerformanceUpdateInterval = 100 * time.Millisecond

	// 健康检查间隔
	HealthCheckInterval = 1 * time.Second

	// 连续失败阈值
	MaxConsecutiveFailures = 3

	// 恢复检查间隔
	RecoveryCheckInterval = 5 * time.Second

	// 最小权重值
	MinWeight = 1

	// 最大权重值
	MaxWeight = 100

	// 权重调整平滑系数 (0-1, 越大调整越激进)
	WeightSmoothingFactor = 0.3

	// 性能指标历史窗口大小
	MetricsWindowSize = 100

	// 最大并发连接数
	MaxConcurrentConnections = 10000
)

// BackendServer 后端服务器接口
type BackendServer interface {
	// GetID 获取服务器ID
	GetID() string

	// GetAddress 获取服务器地址
	GetAddress() string

	// IsHealthy 检查服务器是否健康
	IsHealthy() bool

	// GetMetrics 获取服务器性能指标
	GetMetrics() *ServerMetrics

	// IncrementConnections 增加连接计数
	IncrementConnections()

	// DecrementConnections 减少连接计数
	DecrementConnections()

	// GetActiveConnections 获取当前活跃连接数
	GetActiveConnections() int64
}

// ServerMetrics 服务器性能指标
type ServerMetrics struct {
	CPUUsage          float64       // CPU 使用率 (0-100)
	MemoryUsage       float64       // 内存使用率 (0-100)
	ActiveConnections int64         // 活跃连接数
	Latency           time.Duration // 平均响应延迟
	Timestamp         time.Time     // 指标采集时间
}

// ServerNode 服务器节点（内部使用）
type ServerNode struct {
	server            BackendServer

	// 动态权重
	currentWeight     atomic.Int64 // 当前权重 (1-100)
	baseWeight        int64        // 基础权重

	// 性能评分
	performanceScore  atomic.Int64 // 性能评分 (0-10000, 表示 0.00-100.00)

	// 连接统计
	activeConnections atomic.Int64
	totalConnections  atomic.Uint64

	// 健康状态
	healthy           atomic.Bool
	consecutiveFailures atomic.Uint32
	lastHealthCheck   atomic.Int64 // Unix nano

	// 性能指标历史
	metricsHistory    *CircularBuffer

	// 统计信息
	lastSelectedTime  atomic.Int64 // Unix nano
	selectionCount    atomic.Uint64

	mu                sync.RWMutex
}

// CircularBuffer 循环缓冲区用于存储历史指标
type CircularBuffer struct {
	data     []*ServerMetrics
	head     int
	size     int
	capacity int
	mu       sync.RWMutex
}

// NewCircularBuffer 创建循环缓冲区
func NewCircularBuffer(capacity int) *CircularBuffer {
	return &CircularBuffer{
		data:     make([]*ServerMetrics, capacity),
		capacity: capacity,
	}
}

// Add 添加指标到缓冲区
func (cb *CircularBuffer) Add(metrics *ServerMetrics) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.data[cb.head] = metrics
	cb.head = (cb.head + 1) % cb.capacity
	if cb.size < cb.capacity {
		cb.size++
	}
}

// GetAll 获取所有历史指标
func (cb *CircularBuffer) GetAll() []*ServerMetrics {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	result := make([]*ServerMetrics, 0, cb.size)
	for i := 0; i < cb.size; i++ {
		idx := (cb.head - cb.size + i + cb.capacity) % cb.capacity
		if cb.data[idx] != nil {
			result = append(result, cb.data[idx])
		}
	}
	return result
}

// GetAverage 获取平均指标
func (cb *CircularBuffer) GetAverage() *ServerMetrics {
	metrics := cb.GetAll()
	if len(metrics) == 0 {
		return nil
	}

	avg := &ServerMetrics{}
	var totalLatency time.Duration

	for _, m := range metrics {
		avg.CPUUsage += m.CPUUsage
		avg.MemoryUsage += m.MemoryUsage
		avg.ActiveConnections += m.ActiveConnections
		totalLatency += m.Latency
	}

	count := float64(len(metrics))
	avg.CPUUsage /= count
	avg.MemoryUsage /= count
	avg.ActiveConnections = int64(float64(avg.ActiveConnections) / count)
	avg.Latency = time.Duration(float64(totalLatency) / count)
	avg.Timestamp = time.Now()

	return avg
}

// WeightedLeastConnectionsAlgorithm 加权最小连接算法
type WeightedLeastConnectionsAlgorithm struct {
	nodes             []*ServerNode
	mu                sync.RWMutex

	// 性能监控
	perfMonitorCtx    context.Context
	perfMonitorCancel context.CancelFunc

	// 健康检查
	healthCheckCtx    context.Context
	healthCheckCancel context.CancelFunc

	// 统计信息
	totalRequests     atomic.Uint64
	failedRequests    atomic.Uint64

	// 配置
	config            *AlgorithmConfig
}

// AlgorithmConfig 算法配置
type AlgorithmConfig struct {
	// 性能评分更新间隔
	PerformanceUpdateInterval time.Duration

	// 健康检查间隔
	HealthCheckInterval time.Duration

	// 最大连续失败次数
	MaxConsecutiveFailures uint32

	// 权重平滑系数
	WeightSmoothingFactor float64

	// 指标历史窗口大小
	MetricsWindowSize int

	// 启用性能监控
	EnablePerformanceMonitoring bool

	// 启用健康检查
	EnableHealthCheck bool
}

// DefaultConfig 默认配置
func DefaultConfig() *AlgorithmConfig {
	return &AlgorithmConfig{
		PerformanceUpdateInterval:   PerformanceUpdateInterval,
		HealthCheckInterval:         HealthCheckInterval,
		MaxConsecutiveFailures:      MaxConsecutiveFailures,
		WeightSmoothingFactor:       WeightSmoothingFactor,
		MetricsWindowSize:           MetricsWindowSize,
		EnablePerformanceMonitoring: true,
		EnableHealthCheck:           true,
	}
}

// NewWeightedLeastConnectionsAlgorithm 创建加权最小连接算法实例
func NewWeightedLeastConnectionsAlgorithm(servers []BackendServer, config *AlgorithmConfig) *WeightedLeastConnectionsAlgorithm {
	if config == nil {
		config = DefaultConfig()
	}

	perfCtx, perfCancel := context.WithCancel(context.Background())
	healthCtx, healthCancel := context.WithCancel(context.Background())

	alg := &WeightedLeastConnectionsAlgorithm{
		nodes:             make([]*ServerNode, 0, len(servers)),
		perfMonitorCtx:    perfCtx,
		perfMonitorCancel: perfCancel,
		healthCheckCtx:    healthCtx,
		healthCheckCancel: healthCancel,
		config:            config,
	}

	// 初始化服务器节点
	for _, server := range servers {
		node := &ServerNode{
			server:         server,
			baseWeight:     MaxWeight,
			metricsHistory: NewCircularBuffer(config.MetricsWindowSize),
		}
		node.currentWeight.Store(MaxWeight)
		node.performanceScore.Store(10000) // 初始满分
		node.healthy.Store(true)
		node.lastHealthCheck.Store(time.Now().UnixNano())

		alg.nodes = append(alg.nodes, node)
	}

	// 启动后台任务
	if config.EnablePerformanceMonitoring {
		go alg.performanceMonitorLoop()
	}
	if config.EnableHealthCheck {
		go alg.healthCheckLoop()
	}

	return alg
}

// SelectServer 选择最优服务器
func (alg *WeightedLeastConnectionsAlgorithm) SelectServer() (BackendServer, error) {
	alg.mu.RLock()
	defer alg.mu.RUnlock()

	if len(alg.nodes) == 0 {
		return nil, ErrNoAvailableServers
	}

	var bestNode *ServerNode
	var bestScore float64 = -1

	now := time.Now()

	// 遍历所有节点，计算综合评分
	for _, node := range alg.nodes {
		// 跳过不健康的节点
		if !node.healthy.Load() {
			continue
		}

		// 获取当前指标
		activeConns := node.activeConnections.Load()
		currentWeight := float64(node.currentWeight.Load())
		perfScore := float64(node.performanceScore.Load()) / 100.0 // 转换为 0-100

		// 计算加权连接数（连接数越少越好）
		// 使用反比关系：分数 = 权重 / (连接数 + 1)
		connectionScore := currentWeight / (float64(activeConns) + 1)

		// 结合性能评分（性能越好越好）
		// 综合评分 = 连接评分 * 性能评分系数
		perfFactor := perfScore / 100.0 // 归一化到 0-1
		if perfFactor < 0.1 {
			perfFactor = 0.1 // 最低保持 10% 性能系数
		}

		compositeScore := connectionScore * perfFactor

		// 选择最高评分的节点；分数并列时优先选择被选中次数更少的节点，
		// 保证空闲状态下流量能够轮转，而不是固定落在同一台
		if compositeScore > bestScore+1e-9 ||
			(compositeScore >= bestScore-1e-9 && bestNode != nil &&
				node.selectionCount.Load() < bestNode.selectionCount.Load()) ||
			bestNode == nil {
			bestScore = compositeScore
			bestNode = node
		}
	}

	if bestNode == nil {
		return nil, ErrNoHealthyServers
	}

	// 更新统计信息
	bestNode.activeConnections.Add(1)
	bestNode.totalConnections.Add(1)
	bestNode.selectionCount.Add(1)
	bestNode.lastSelectedTime.Store(now.UnixNano())
	alg.totalRequests.Add(1)

	return bestNode.server, nil
}

// ReleaseServer 释放服务器连接
func (alg *WeightedLeastConnectionsAlgorithm) ReleaseServer(server BackendServer) {
	alg.mu.RLock()
	defer alg.mu.RUnlock()

	for _, node := range alg.nodes {
		if node.server.GetID() == server.GetID() {
			current := node.activeConnections.Load()
			if current > 0 {
				node.activeConnections.Add(-1)
			}
			break
		}
	}
}

// calculatePerformanceScore 计算性能评分
// 返回值范围: 0-10000 (表示 0.00-100.00)
func (alg *WeightedLeastConnectionsAlgorithm) calculatePerformanceScore(node *ServerNode) int64 {
	metrics := node.server.GetMetrics()
	if metrics == nil {
		return 5000 // 默认中等评分
	}

	// 存储到历史记录
	node.metricsHistory.Add(metrics)

	// 获取平均指标（平滑处理）
	avgMetrics := node.metricsHistory.GetAverage()
	if avgMetrics == nil {
		avgMetrics = metrics
	}

	// CPU 评分 (使用率越低越好)
	cpuScore := (100.0 - avgMetrics.CPUUsage) * WeightCPU

	// 内存评分 (使用率越低越好)
	memScore := (100.0 - avgMetrics.MemoryUsage) * WeightMemory

	// 连接数评分 (连接数越少越好)
	maxConns := float64(MaxConcurrentConnections)
	connUsage := (float64(avgMetrics.ActiveConnections) / maxConns) * 100.0
	if connUsage > 100.0 {
		connUsage = 100.0
	}
	connScore := (100.0 - connUsage) * WeightConnections

	// 延迟评分 (延迟越低越好)
	// 假设 100ms 是理想延迟，1000ms 是可接受上限
	latencyMs := float64(avgMetrics.Latency.Milliseconds())
	latencyScore := 0.0
	if latencyMs <= 100 {
		latencyScore = 100.0
	} else if latencyMs >= 1000 {
		latencyScore = 0.0
	} else {
		// 线性衰减
		latencyScore = 100.0 - ((latencyMs - 100.0) / 900.0 * 100.0)
	}
	latencyScore *= WeightLatency

	// 综合评分
	totalScore := cpuScore + memScore + connScore + latencyScore

	// 转换为整数 (0-10000)
	return int64(totalScore * 100.0)
}

// updateDynamicWeight 更新动态权重
func (alg *WeightedLeastConnectionsAlgorithm) updateDynamicWeight(node *ServerNode, perfScore int64) {
	// 性能评分转换为权重 (0-100)
	targetWeight := (perfScore * MaxWeight) / 10000
	if targetWeight < MinWeight {
		targetWeight = MinWeight
	}

	// 平滑调整权重
	currentWeight := node.currentWeight.Load()
	smoothingFactor := alg.config.WeightSmoothingFactor
	newWeight := int64(float64(currentWeight)*(1-smoothingFactor) + float64(targetWeight)*smoothingFactor)

	if newWeight < MinWeight {
		newWeight = MinWeight
	}
	if newWeight > MaxWeight {
		newWeight = MaxWeight
	}

	node.currentWeight.Store(newWeight)
}

// performanceMonitorLoop 性能监控循环
func (alg *WeightedLeastConnectionsAlgorithm) performanceMonitorLoop() {
	ticker := time.NewTicker(alg.config.PerformanceUpdateInterval)
	defer ticker.Stop()

	for {
		select {
		case <-alg.perfMonitorCtx.Done():
			return
		case <-ticker.C:
			alg.updateAllPerformanceScores()
		}
	}
}

// updateAllPerformanceScores 更新所有节点的性能评分
func (alg *WeightedLeastConnectionsAlgorithm) updateAllPerformanceScores() {
	alg.mu.RLock()
	defer alg.mu.RUnlock()

	for _, node := range alg.nodes {
		if !node.healthy.Load() {
			continue
		}

		// 计算性能评分
		perfScore := alg.calculatePerformanceScore(node)
		node.performanceScore.Store(perfScore)

		// 更新动态权重
		alg.updateDynamicWeight(node, perfScore)
	}
}

// healthCheckLoop 健康检查循环
func (alg *WeightedLeastConnectionsAlgorithm) healthCheckLoop() {
	ticker := time.NewTicker(alg.config.HealthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-alg.healthCheckCtx.Done():
			return
		case <-ticker.C:
			alg.performHealthChecks()
		}
	}
}

// performHealthChecks 执行健康检查
func (alg *WeightedLeastConnectionsAlgorithm) performHealthChecks() {
	alg.mu.RLock()
	defer alg.mu.RUnlock()

	for _, node := range alg.nodes {
		healthy := node.server.IsHealthy()
		wasHealthy := node.healthy.Load()

		if healthy {
			// 服务器健康
			if !wasHealthy {
				// 从不健康恢复
				node.healthy.Store(true)
				node.consecutiveFailures.Store(0)
				node.currentWeight.Store(node.baseWeight)
				node.performanceScore.Store(10000)
			}
		} else {
			// 服务器不健康
			failures := node.consecutiveFailures.Add(1)

			if failures >= alg.config.MaxConsecutiveFailures {
				if wasHealthy {
					// 标记为不健康
					node.healthy.Store(false)
					alg.failedRequests.Add(1)
				}
			}
		}

		node.lastHealthCheck.Store(time.Now().UnixNano())
	}
}

// GetStatistics 获取算法统计信息
func (alg *WeightedLeastConnectionsAlgorithm) GetStatistics() *AlgorithmStatistics {
	alg.mu.RLock()
	defer alg.mu.RUnlock()

	stats := &AlgorithmStatistics{
		TotalRequests:  alg.totalRequests.Load(),
		FailedRequests: alg.failedRequests.Load(),
		ServerStats:    make([]*ServerStatistics, 0, len(alg.nodes)),
	}

	for _, node := range alg.nodes {
		serverStats := &ServerStatistics{
			ServerID:          node.server.GetID(),
			Address:           node.server.GetAddress(),
			Healthy:           node.healthy.Load(),
			CurrentWeight:     node.currentWeight.Load(),
			PerformanceScore:  float64(node.performanceScore.Load()) / 100.0,
			ActiveConnections: node.activeConnections.Load(),
			TotalConnections:  node.totalConnections.Load(),
			SelectionCount:    node.selectionCount.Load(),
		}

		lastSelected := node.lastSelectedTime.Load()
		if lastSelected > 0 {
			serverStats.LastSelectedTime = time.Unix(0, lastSelected)
		}

		stats.ServerStats = append(stats.ServerStats, serverStats)
	}

	return stats
}

// AlgorithmStatistics 算法统计信息
type AlgorithmStatistics struct {
	TotalRequests  uint64
	FailedRequests uint64
	ServerStats    []*ServerStatistics
}

// ServerStatistics 服务器统计信息
type ServerStatistics struct {
	ServerID          string
	Address           string
	Healthy           bool
	CurrentWeight     int64
	PerformanceScore  float64
	ActiveConnections int64
	TotalConnections  uint64
	SelectionCount    uint64
	LastSelectedTime  time.Time
}

// Stop 停止算法
func (alg *WeightedLeastConnectionsAlgorithm) Stop() {
	if alg.perfMonitorCancel != nil {
		alg.perfMonitorCancel()
	}
	if alg.healthCheckCancel != nil {
		alg.healthCheckCancel()
	}
}

// AddServer 动态添加服务器
func (alg *WeightedLeastConnectionsAlgorithm) AddServer(server BackendServer) {
	alg.mu.Lock()
	defer alg.mu.Unlock()

	// 检查是否已存在
	for _, node := range alg.nodes {
		if node.server.GetID() == server.GetID() {
			return
		}
	}

	// 创建新节点
	node := &ServerNode{
		server:         server,
		baseWeight:     MaxWeight,
		metricsHistory: NewCircularBuffer(alg.config.MetricsWindowSize),
	}
	node.currentWeight.Store(MaxWeight)
	node.performanceScore.Store(10000)
	node.healthy.Store(true)
	node.lastHealthCheck.Store(time.Now().UnixNano())

	alg.nodes = append(alg.nodes, node)
}

// RemoveServer 动态移除服务器
func (alg *WeightedLeastConnectionsAlgorithm) RemoveServer(serverID string) {
	alg.mu.Lock()
	defer alg.mu.Unlock()

	for i, node := range alg.nodes {
		if node.server.GetID() == serverID {
			// 等待活跃连接清零（带超时）
			timeout := time.After(30 * time.Second)
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()

			for {
				select {
				case <-timeout:
					// 超时，强制移除
					goto remove
				case <-ticker.C:
					if node.activeConnections.Load() == 0 {
						goto remove
					}
				}
			}

		remove:
			alg.nodes = append(alg.nodes[:i], alg.nodes[i+1:]...)
			break
		}
	}
}

// 错误定义
var (
	ErrNoAvailableServers = &LoadBalancerError{Code: "NO_SERVERS", Message: "no available servers"}
	ErrNoHealthyServers   = &LoadBalancerError{Code: "NO_HEALTHY_SERVERS", Message: "no healthy servers available"}
)

// LoadBalancerError 负载均衡错误
type LoadBalancerError struct {
	Code    string
	Message string
}

func (e *LoadBalancerError) Error() string {
	return e.Message
}
