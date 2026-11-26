package models

import (
	"time"
)

// Server 服务器信息
type Server struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"not null;uniqueIndex"`
	Host      string    `json:"host" gorm:"not null"`
	Port      int       `json:"port" gorm:"default:22"`
	Username  string    `json:"username" gorm:"not null"`
	Password  string    `json:"password,omitempty"`
	SSHKey    string    `json:"ssh_key,omitempty" gorm:"type:text"`
	Status    string    `json:"status" gorm:"default:'unknown'"` // unknown, healthy, unhealthy, offline
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Instance New API 实例
type Instance struct {
	ID          uint      `json:"id" gorm:"primaryKey"`
	ServerID    uint      `json:"server_id" gorm:"not null"`
	Server      Server    `json:"server" gorm:"foreignKey:ServerID"`
	Name        string    `json:"name" gorm:"not null"`
	Port        int       `json:"port" gorm:"default:3000"`
	ContainerID string    `json:"container_id"`
	Image       string    `json:"image" gorm:"default:'calciumion/new-api-horizon:latest'"`
	Status      string    `json:"status" gorm:"default:'stopped'"` // running, stopped, error
	Version     string    `json:"version"`
	Weight      float64   `json:"weight" gorm:"default:1.0"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Metrics 性能指标
type Metrics struct {
	ID           uint      `json:"id" gorm:"primaryKey"`
	InstanceID   uint      `json:"instance_id" gorm:"not null;index"`
	Instance     Instance  `json:"instance,omitempty" gorm:"foreignKey:InstanceID"`
	CPU          float64   `json:"cpu"`          // CPU 使用率 (%)
	Memory       float64   `json:"memory"`       // 内存使用率 (%)
	Connections  int       `json:"connections"`  // 活跃连接数
	QPS          float64   `json:"qps"`          // 每秒请求数
	LatencyP50   int64     `json:"latency_p50"`  // P50 延迟 (ms)
	LatencyP95   int64     `json:"latency_p95"`  // P95 延迟 (ms)
	LatencyP99   int64     `json:"latency_p99"`  // P99 延迟 (ms)
	ErrorRate    float64   `json:"error_rate"`   // 错误率 (%)
	HealthScore  float64   `json:"health_score"` // 健康评分 (0-100)
	Timestamp    time.Time `json:"timestamp" gorm:"index"`
}

// HealthCheck 健康检查记录
type HealthCheck struct {
	ID         uint      `json:"id" gorm:"primaryKey"`
	InstanceID uint      `json:"instance_id" gorm:"not null;index"`
	Success    bool      `json:"success"`
	Latency    int64     `json:"latency"` // ms
	Error      string    `json:"error,omitempty"`
	Timestamp  time.Time `json:"timestamp" gorm:"index"`
}

// DeploymentLog 部署日志
type DeploymentLog struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	ServerID  uint      `json:"server_id" gorm:"not null;index"`
	Action    string    `json:"action"` // deploy, start, stop, restart, remove
	Status    string    `json:"status"` // pending, running, success, failed
	Output    string    `json:"output" gorm:"type:text"`
	Error     string    `json:"error,omitempty" gorm:"type:text"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UpdateTask 更新任务
type UpdateTask struct {
	ID             uint      `json:"id" gorm:"primaryKey"`
	FromVersion    string    `json:"from_version"`
	ToVersion      string    `json:"to_version"`
	Strategy       string    `json:"strategy"` // rolling, canary, immediate
	Status         string    `json:"status"`   // pending, running, success, failed, rollback
	Progress       int       `json:"progress"` // 0-100
	CanaryInstance uint      `json:"canary_instance,omitempty"`
	Output         string    `json:"output" gorm:"type:text"`
	Error          string    `json:"error,omitempty" gorm:"type:text"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
}

// Alert 告警记录
type Alert struct {
	ID         uint      `json:"id" gorm:"primaryKey"`
	InstanceID uint      `json:"instance_id" gorm:"index"`
	Type       string    `json:"type"` // high_cpu, high_memory, high_latency, high_error_rate, instance_down
	Level      string    `json:"level"` // warning, critical
	Message    string    `json:"message"`
	Value      float64   `json:"value"`
	Threshold  float64   `json:"threshold"`
	Status     string    `json:"status" gorm:"default:'active'"` // active, resolved, acknowledged
	CreatedAt  time.Time `json:"created_at" gorm:"index"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// Config 系统配置
type Config struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Key       string    `json:"key" gorm:"uniqueIndex;not null"`
	Value     string    `json:"value" gorm:"type:text"`
	Category  string    `json:"category"` // database, redis, performance, monitoring, alert
	UpdatedAt time.Time `json:"updated_at"`
}
