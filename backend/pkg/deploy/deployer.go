package deploy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// LogCallback 日志回调函数类型
type LogCallback func(line string)

// Deployer 部署器
type Deployer struct {
	client   *ssh.Client
	sftp     *sftp.Client
	host     string
	port     int
	username string
	password string
	keyPath  string
	mu       sync.Mutex
}

// Config 部署配置
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	KeyPath  string
}

// DeployOptions 部署选项
type DeployOptions struct {
	ComposeFile    string            // docker-compose.yml 本地路径
	RemotePath     string            // 远程部署目录
	ProjectName    string            // Docker Compose 项目名
	EnvVars        map[string]string // 环境变量
	PullImages     bool              // 是否拉取最新镜像
	ForceRecreate  bool              // 是否强制重建容器
	RemoveOrphans  bool              // 是否移除孤立容器
	Timeout        time.Duration     // 部署超时时间
}

// DefaultHighPerformanceEnvVars 返回高性能默认环境变量配置
func DefaultHighPerformanceEnvVars() map[string]string {
	return map[string]string{
		// New API 高性能配置
		"SQL_DSN":                    "", // 需要外部提供
		"REDIS_CONN_STRING":          "", // 需要外部提供
		"SESSION_SECRET":             "", // 需要外部提供

		// 数据库连接池配置（高性能）
		"DB_MAX_OPEN_CONNS":          "200",  // 最大打开连接数
		"DB_MAX_IDLE_CONNS":          "100",  // 最大空闲连接数
		"DB_CONN_MAX_LIFETIME":       "3600", // 连接最大生命周期（秒）
		"DB_CONN_MAX_IDLE_TIME":      "600",  // 连接最大空闲时间（秒）

		// Redis 连接池配置（高性能）
		"REDIS_MAX_IDLE":             "100",  // 最大空闲连接数
		"REDIS_MAX_ACTIVE":           "500",  // 最大活跃连接数
		"REDIS_IDLE_TIMEOUT":         "300",  // 空闲超时（秒）
		"REDIS_WAIT":                 "true", // 连接池满时等待
		"REDIS_MAX_CONN_LIFETIME":    "3600", // 连接最大生命周期（秒）

		// HTTP 服务器配置（高性能）
		"PORT":                       "3000",
		"GIN_MODE":                   "release",
		"SERVER_READ_TIMEOUT":        "30",   // 读超时（秒）
		"SERVER_WRITE_TIMEOUT":       "30",   // 写超时（秒）
		"SERVER_IDLE_TIMEOUT":        "120",  // 空闲超时（秒）
		"SERVER_MAX_HEADER_BYTES":    "1048576", // 1MB

		// 并发与性能配置
		"GOMAXPROCS":                 "0",    // 使用所有 CPU 核心
		"WORKER_POOL_SIZE":           "1000", // 工作池大小
		"REQUEST_QUEUE_SIZE":         "10000", // 请求队列大小
		"CHANNEL_BUFFER_SIZE":        "1000", // 通道缓冲大小

		// 缓存配置
		"CACHE_ENABLED":              "true",
		"CACHE_TTL":                  "300",   // 缓存过期时间（秒）
		"CACHE_MAX_SIZE":             "10000", // 缓存最大条目数
		"MEMORY_CACHE_ENABLED":       "true",  // 启用内存缓存
		"MEMORY_CACHE_CLEANUP_INTERVAL": "600", // 内存缓存清理间隔（秒）

		// 日志配置（生产优化）
		"LOG_LEVEL":                  "info",
		"LOG_FORMAT":                 "json",
		"LOG_OUTPUT":                 "stdout",
		"LOG_SAMPLING_ENABLED":       "true",  // 启用日志采样（降低日志量）
		"LOG_SAMPLING_INITIAL":       "100",   // 初始日志数量
		"LOG_SAMPLING_THEREAFTER":    "10",    // 之后每 N 条记录一次

		// 监控与指标
		"METRICS_ENABLED":            "true",
		"METRICS_PORT":               "9090",
		"METRICS_PATH":               "/metrics",
		"HEALTH_CHECK_ENABLED":       "true",
		"HEALTH_CHECK_INTERVAL":      "10",    // 健康检查间隔（秒）

		// 限流与熔断配置（高并发）
		"RATE_LIMIT_ENABLED":         "true",
		"RATE_LIMIT_REQUESTS":        "10000", // 每秒请求数限制
		"RATE_LIMIT_BURST":           "20000", // 突发请求数
		"CIRCUIT_BREAKER_ENABLED":    "true",
		"CIRCUIT_BREAKER_THRESHOLD":  "50",    // 错误率阈值（%）
		"CIRCUIT_BREAKER_TIMEOUT":    "60",    // 熔断超时（秒）

		// 超时配置（优化响应）
		"REQUEST_TIMEOUT":            "30",    // 请求超时（秒）
		"DATABASE_TIMEOUT":           "10",    // 数据库查询超时（秒）
		"REDIS_TIMEOUT":              "5",     // Redis 操作超时（秒）
		"HTTP_CLIENT_TIMEOUT":        "30",    // HTTP 客户端超时（秒）

		// 批处理配置（提升吞吐）
		"BATCH_SIZE":                 "1000",  // 批处理大小
		"BATCH_TIMEOUT":              "100",   // 批处理超时（毫秒）
		"BULK_INSERT_SIZE":           "500",   // 批量插入大小

		// 压缩与优化
		"GZIP_ENABLED":               "true",  // 启用 Gzip 压缩
		"GZIP_LEVEL":                 "6",     // 压缩级别（1-9）
		"RESPONSE_COMPRESSION":       "true",  // 响应压缩

		// 连接复用与 Keep-Alive
		"HTTP_KEEP_ALIVE":            "true",
		"HTTP_MAX_IDLE_CONNS":        "1000",  // 最大空闲连接
		"HTTP_MAX_IDLE_CONNS_PER_HOST": "200", // 每主机最大空闲连接
		"HTTP_IDLE_CONN_TIMEOUT":     "90",    // 空闲连接超时（秒）

		// 内存管理
		"GOMEMLIMIT":                 "0",     // 软内存限制（字节，0=不限制）
		"GOGC":                       "100",   // GC 目标百分比
		"GODEBUG":                    "",      // 调试选项

		// 预热与准备
		"WARMUP_ENABLED":             "true",  // 启用预热
		"WARMUP_REQUESTS":            "100",   // 预热请求数
		"PRELOAD_CACHE":              "true",  // 预加载缓存

		// 安全配置（高性能下的安全）
		"CORS_ENABLED":               "true",
		"CORS_ORIGINS":               "*",
		"CSRF_ENABLED":               "false", // 高性能场景可关闭 CSRF（API）
		"RATE_LIMIT_TRUST_PROXY":     "true",  // 信任代理（负载均衡后）

		// 其他优化
		"ENABLE_PPROF":               "false", // 生产环境关闭 pprof
		"ENABLE_SWAGGER":             "false", // 生产环境关闭 Swagger
		"TIMEZONE":                   "Asia/Shanghai",
		"LANGUAGE":                   "zh-CN",
	}
}

// NewDeployer 创建新的部署器
func NewDeployer(cfg Config) (*Deployer, error) {
	deployer := &Deployer{
		host:     cfg.Host,
		port:     cfg.Port,
		username: cfg.Username,
		password: cfg.Password,
		keyPath:  cfg.KeyPath,
	}

	if err := deployer.Connect(); err != nil {
		return nil, fmt.Errorf("连接失败: %w", err)
	}

	return deployer, nil
}

// Connect 建立 SSH 连接
func (d *Deployer) Connect() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	config := &ssh.ClientConfig{
		User:            d.username,
		Timeout:         30 * time.Second,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // 生产环境应验证主机密钥
	}

	// 配置认证方式
	if d.keyPath != "" {
		key, err := os.ReadFile(d.keyPath)
		if err != nil {
			return fmt.Errorf("读取密钥文件失败: %w", err)
		}

		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			return fmt.Errorf("解析私钥失败: %w", err)
		}

		config.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	} else if d.password != "" {
		config.Auth = []ssh.AuthMethod{ssh.Password(d.password)}
	} else {
		return fmt.Errorf("必须提供密码或密钥")
	}

	// 建立 SSH 连接
	addr := fmt.Sprintf("%s:%d", d.host, d.port)
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}

	d.client = client

	// 建立 SFTP 连接
	sftp, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return fmt.Errorf("SFTP 连接失败: %w", err)
	}

	d.sftp = sftp

	return nil
}

// Close 关闭连接
func (d *Deployer) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	var errs []error

	if d.sftp != nil {
		if err := d.sftp.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 SFTP: %w", err))
		}
	}

	if d.client != nil {
		if err := d.client.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 SSH: %w", err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("关闭连接时出错: %v", errs)
	}

	return nil
}

// UploadFile 上传文件到远程服务器
func (d *Deployer) UploadFile(localPath, remotePath string, callback LogCallback) error {
	if callback != nil {
		callback(fmt.Sprintf("[上传] 开始上传文件: %s -> %s", localPath, remotePath))
	}

	// 确保远程目录存在
	remoteDir := filepath.Dir(remotePath)
	if err := d.sftp.MkdirAll(remoteDir); err != nil {
		return fmt.Errorf("创建远程目录失败: %w", err)
	}

	// 打开本地文件
	srcFile, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("打开本地文件失败: %w", err)
	}
	defer srcFile.Close()

	// 创建远程文件
	dstFile, err := d.sftp.Create(remotePath)
	if err != nil {
		return fmt.Errorf("创建远程文件失败: %w", err)
	}
	defer dstFile.Close()

	// 复制文件内容
	written, err := io.Copy(dstFile, srcFile)
	if err != nil {
		return fmt.Errorf("上传文件失败: %w", err)
	}

	if callback != nil {
		callback(fmt.Sprintf("[上传] 文件上传成功，大小: %d 字节", written))
	}

	return nil
}

// ExecuteCommand 执行远程命令并实时返回输出
func (d *Deployer) ExecuteCommand(ctx context.Context, cmd string, callback LogCallback) error {
	session, err := d.client.NewSession()
	if err != nil {
		return fmt.Errorf("创建会话失败: %w", err)
	}
	defer session.Close()

	// 获取标准输出和标准错误的管道
	stdout, err := session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("获取 stdout 失败: %w", err)
	}

	stderr, err := session.StderrPipe()
	if err != nil {
		return fmt.Errorf("获取 stderr 失败: %w", err)
	}

	// 启动命令
	if err := session.Start(cmd); err != nil {
		return fmt.Errorf("启动命令失败: %w", err)
	}

	// 创建等待组
	var wg sync.WaitGroup
	wg.Add(2)

	// 实时读取标准输出
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			if callback != nil {
				callback(line)
			}
		}
	}()

	// 实时读取标准错误
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			if callback != nil {
				callback(fmt.Sprintf("[错误] %s", line))
			}
		}
	}()

	// 等待命令完成或上下文取消
	done := make(chan error, 1)
	go func() {
		done <- session.Wait()
	}()

	select {
	case <-ctx.Done():
		session.Signal(ssh.SIGKILL)
		return ctx.Err()
	case err := <-done:
		wg.Wait()
		if err != nil {
			return fmt.Errorf("命令执行失败: %w", err)
		}
	}

	return nil
}

// Deploy 执行部署流程
func (d *Deployer) Deploy(ctx context.Context, opts DeployOptions, callback LogCallback) error {
	if callback != nil {
		callback(fmt.Sprintf("[部署] 开始部署项目: %s", opts.ProjectName))
		callback(fmt.Sprintf("[部署] 目标目录: %s", opts.RemotePath))
	}

	// 1. 上传 docker-compose.yml
	remoteComposeFile := filepath.Join(opts.RemotePath, "docker-compose.yml")
	if err := d.UploadFile(opts.ComposeFile, remoteComposeFile, callback); err != nil {
		return fmt.Errorf("上传 docker-compose.yml 失败: %w", err)
	}

	// 2. 创建 .env 文件（如果提供了环境变量）
	if len(opts.EnvVars) > 0 {
		if callback != nil {
			callback(fmt.Sprintf("[部署] 创建环境变量文件（%d 个变量）", len(opts.EnvVars)))
		}

		envContent := buildEnvFileContent(opts.EnvVars)
		remoteEnvFile := filepath.Join(opts.RemotePath, ".env")

		if err := d.uploadContent(remoteEnvFile, envContent); err != nil {
			return fmt.Errorf("上传 .env 文件失败: %w", err)
		}
	}

	// 3. 拉取最新镜像（如果需要）
	if opts.PullImages {
		if callback != nil {
			callback("[部署] 拉取 Docker 镜像...")
		}

		pullCmd := fmt.Sprintf("cd %s && docker-compose -p %s pull", opts.RemotePath, opts.ProjectName)
		if err := d.ExecuteCommand(ctx, pullCmd, callback); err != nil {
			return fmt.Errorf("拉取镜像失败: %w", err)
		}
	}

	// 4. 停止旧容器
	if callback != nil {
		callback("[部署] 停止旧容器...")
	}

	stopCmd := fmt.Sprintf("cd %s && docker-compose -p %s down", opts.RemotePath, opts.ProjectName)
	if opts.RemoveOrphans {
		stopCmd += " --remove-orphans"
	}

	if err := d.ExecuteCommand(ctx, stopCmd, callback); err != nil {
		if callback != nil {
			callback(fmt.Sprintf("[警告] 停止容器失败（可能是首次部署）: %v", err))
		}
	}

	// 5. 启动新容器
	if callback != nil {
		callback("[部署] 启动新容器...")
	}

	upCmd := fmt.Sprintf("cd %s && docker-compose -p %s up -d", opts.RemotePath, opts.ProjectName)
	if opts.ForceRecreate {
		upCmd += " --force-recreate"
	}
	if opts.RemoveOrphans {
		upCmd += " --remove-orphans"
	}

	if err := d.ExecuteCommand(ctx, upCmd, callback); err != nil {
		return fmt.Errorf("启动容器失败: %w", err)
	}

	// 6. 检查容器状态
	if callback != nil {
		callback("[部署] 检查容器状态...")
	}

	psCmd := fmt.Sprintf("cd %s && docker-compose -p %s ps", opts.RemotePath, opts.ProjectName)
	if err := d.ExecuteCommand(ctx, psCmd, callback); err != nil {
		return fmt.Errorf("检查容器状态失败: %w", err)
	}

	if callback != nil {
		callback(fmt.Sprintf("[部署] 项目 %s 部署成功", opts.ProjectName))
	}

	return nil
}

// uploadContent 上传文本内容到远程文件
func (d *Deployer) uploadContent(remotePath, content string) error {
	// 确保远程目录存在
	remoteDir := filepath.Dir(remotePath)
	if err := d.sftp.MkdirAll(remoteDir); err != nil {
		return fmt.Errorf("创建远程目录失败: %w", err)
	}

	// 创建远程文件
	dstFile, err := d.sftp.Create(remotePath)
	if err != nil {
		return fmt.Errorf("创建远程文件失败: %w", err)
	}
	defer dstFile.Close()

	// 写入内容
	if _, err := dstFile.Write([]byte(content)); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}

	return nil
}

// buildEnvFileContent 构建 .env 文件内容
func buildEnvFileContent(envVars map[string]string) string {
	var lines []string

	// 添加文件头注释
	lines = append(lines, "# 自动生成的环境变量配置文件")
	lines = append(lines, fmt.Sprintf("# 生成时间: %s", time.Now().Format("2006-01-02 15:04:05")))
	lines = append(lines, "")

	// 添加环境变量
	for key, value := range envVars {
		// 如果值包含空格或特殊字符，使用引号包裹
		if strings.ContainsAny(value, " \t\n\"'$`\\") {
			value = fmt.Sprintf("\"%s\"", strings.ReplaceAll(value, "\"", "\\\""))
		}
		lines = append(lines, fmt.Sprintf("%s=%s", key, value))
	}

	return strings.Join(lines, "\n")
}

// GetContainerLogs 获取容器日志
func (d *Deployer) GetContainerLogs(ctx context.Context, projectName, serviceName string, follow bool, tail int, callback LogCallback) error {
	cmd := fmt.Sprintf("docker-compose -p %s logs", projectName)

	if serviceName != "" {
		cmd += fmt.Sprintf(" %s", serviceName)
	}

	if follow {
		cmd += " -f"
	}

	if tail > 0 {
		cmd += fmt.Sprintf(" --tail=%d", tail)
	}

	return d.ExecuteCommand(ctx, cmd, callback)
}

// RestartService 重启服务
func (d *Deployer) RestartService(ctx context.Context, projectName, serviceName string, callback LogCallback) error {
	if callback != nil {
		callback(fmt.Sprintf("[重启] 正在重启服务: %s", serviceName))
	}

	cmd := fmt.Sprintf("docker-compose -p %s restart %s", projectName, serviceName)

	if err := d.ExecuteCommand(ctx, cmd, callback); err != nil {
		return fmt.Errorf("重启服务失败: %w", err)
	}

	if callback != nil {
		callback(fmt.Sprintf("[重启] 服务 %s 重启成功", serviceName))
	}

	return nil
}

// StopService 停止服务
func (d *Deployer) StopService(ctx context.Context, projectName, serviceName string, callback LogCallback) error {
	if callback != nil {
		callback(fmt.Sprintf("[停止] 正在停止服务: %s", serviceName))
	}

	cmd := fmt.Sprintf("docker-compose -p %s stop %s", projectName, serviceName)

	if err := d.ExecuteCommand(ctx, cmd, callback); err != nil {
		return fmt.Errorf("停止服务失败: %w", err)
	}

	if callback != nil {
		callback(fmt.Sprintf("[停止] 服务 %s 已停止", serviceName))
	}

	return nil
}

// RemoveService 移除服务
func (d *Deployer) RemoveService(ctx context.Context, projectName, serviceName string, callback LogCallback) error {
	if callback != nil {
		callback(fmt.Sprintf("[移除] 正在移除服务: %s", serviceName))
	}

	cmd := fmt.Sprintf("docker-compose -p %s rm -f -s %s", projectName, serviceName)

	if err := d.ExecuteCommand(ctx, cmd, callback); err != nil {
		return fmt.Errorf("移除服务失败: %w", err)
	}

	if callback != nil {
		callback(fmt.Sprintf("[移除] 服务 %s 已移除", serviceName))
	}

	return nil
}

// GetServiceStatus 获取服务状态
func (d *Deployer) GetServiceStatus(ctx context.Context, projectName string, callback LogCallback) error {
	cmd := fmt.Sprintf("docker-compose -p %s ps -a", projectName)
	return d.ExecuteCommand(ctx, cmd, callback)
}

// IsConnected 检查连接状态
func (d *Deployer) IsConnected() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.client != nil && d.sftp != nil
}

// Reconnect 重新连接
func (d *Deployer) Reconnect() error {
	if err := d.Close(); err != nil {
		// 忽略关闭错误，继续重连
	}
	return d.Connect()
}
