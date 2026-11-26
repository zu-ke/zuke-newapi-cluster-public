package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"newapi-lb/pkg/deploy"
	"newapi-lb/pkg/models"
	"newapi-lb/pkg/updater"
)

// Store 服务器信息的轻量存储（内存为主，可选落盘）
type Store struct {
	mu      sync.RWMutex
	servers map[uint]*models.Server
	seq     uint
	path    string
}

func NewStore(path string) *Store {
	s := &Store{servers: make(map[uint]*models.Server), path: path}
	s.load()
	return s
}

func (s *Store) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var list []*models.Server
	if json.Unmarshal(data, &list) != nil {
		return
	}
	for _, srv := range list {
		s.servers[srv.ID] = srv
		if srv.ID > s.seq {
			s.seq = srv.ID
		}
	}
}

func (s *Store) persist() {
	if s.path == "" {
		return
	}
	list := make([]*models.Server, 0, len(s.servers))
	for _, srv := range s.servers {
		list = append(list, srv)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o600)
}

func (s *Store) List() []*models.Server {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*models.Server, 0, len(s.servers))
	for _, srv := range s.servers {
		cp := *srv
		cp.Password = ""
		cp.SSHKey = ""
		list = append(list, &cp)
	}
	return list
}

func (s *Store) Get(id uint) *models.Server {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.servers[id]
}

func (s *Store) Create(srv *models.Server) *models.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	srv.ID = s.seq
	srv.Status = "unknown"
	srv.CreatedAt = time.Now()
	srv.UpdatedAt = srv.CreatedAt
	s.servers[srv.ID] = srv
	s.persist()
	return srv
}

func (s *Store) Update(id uint, patch *models.Server) *models.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv, ok := s.servers[id]
	if !ok {
		return nil
	}
	if patch.Name != "" {
		srv.Name = patch.Name
	}
	if patch.Host != "" {
		srv.Host = patch.Host
	}
	if patch.Port > 0 {
		srv.Port = patch.Port
	}
	if patch.Username != "" {
		srv.Username = patch.Username
	}
	if patch.Password != "" {
		srv.Password = patch.Password
	}
	if patch.SSHKey != "" {
		srv.SSHKey = patch.SSHKey
	}
	srv.UpdatedAt = time.Now()
	s.persist()
	return srv
}

func (s *Store) Delete(id uint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.servers[id]; !ok {
		return false
	}
	delete(s.servers, id)
	s.persist()
	return true
}

// Handler API 处理器
type Handler struct {
	store    *Store
	updater  *updater.Updater
	strategy updater.Config
	strategyMu sync.RWMutex
	tasks    []*models.UpdateTask
	tasksMu  sync.Mutex
}

func NewHandler(store *Store) *Handler {
	cfg := updater.LoadConfigFromEnv()
	return &Handler{
		store:    store,
		updater:  updater.NewUpdater(cfg, nil),
		strategy: *cfg,
	}
}

// Register 注册路由
func (h *Handler) Register(r *gin.RouterGroup) {
	servers := r.Group("/servers")
	{
		servers.GET("", h.listServers)
		servers.POST("", h.createServer)
		servers.PUT("/:id", h.updateServer)
		servers.DELETE("/:id", h.deleteServer)
		servers.POST("/:id/deploy", h.deployServer)
	}

	au := r.Group("/auto-update")
	{
		au.GET("/strategy", h.getStrategy)
		au.POST("/strategy", h.setStrategy)
		au.GET("/history", h.getHistory)
		au.GET("/check", h.checkUpdate)
		au.POST("/trigger", h.triggerUpdate)
		au.GET("/progress/:id", h.getProgress)
		au.POST("/rollback/:id", h.rollback)
	}

	r.GET("/ws", h.websocket)
}

func (h *Handler) listServers(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": h.store.List()})
}

func (h *Handler) createServer(c *gin.Context) {
	var srv models.Server
	if err := c.ShouldBindJSON(&srv); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if srv.Name == "" || srv.Host == "" || srv.Username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name、host、username 为必填项"})
		return
	}
	if srv.Port == 0 {
		srv.Port = 22
	}
	created := h.store.Create(&srv)
	created.Password = ""
	created.SSHKey = ""
	c.JSON(http.StatusCreated, gin.H{"data": created})
}

func (h *Handler) updateServer(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var patch models.Server
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated := h.store.Update(id, &patch)
	if updated == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "server not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (h *Handler) deleteServer(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if !h.store.Delete(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "server not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

type deployRequest struct {
	InstanceName  string `json:"instance_name"`
	RemotePath    string `json:"remote_path"`
	Port          int    `json:"port"`
	DBPassword    string `json:"db_password"`
	SessionSecret string `json:"session_secret"`
	CryptoSecret  string `json:"crypto_secret"`
}

func (h *Handler) deployServer(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	srv := h.store.Get(id)
	if srv == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "server not found"})
		return
	}

	var req deployRequest
	_ = c.ShouldBindJSON(&req)
	if req.InstanceName == "" {
		req.InstanceName = "newapi-" + srv.Name
	}
	if req.Port == 0 {
		req.Port = 3000
	}

	d, err := deploy.NewDeployer(deploy.Config{
		Host:     srv.Host,
		Port:     srv.Port,
		Username: srv.Username,
		Password: srv.Password,
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	defer d.Close()

	composePath, err := writeComposeTemplate(req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer os.RemoveAll(filepath.Dir(composePath))

	var logs []string
	cb := func(line string) { logs = append(logs, line) }

	opts := deploy.DeployOptions{
		ComposeFile:    composePath,
		RemotePath:     req.RemotePath,
		ProjectName:    req.InstanceName,
		EnvVars:        deploy.DefaultHighPerformanceEnvVars(),
		PullImages:     true,
		ForceRecreate:  true,
		RemoveOrphans:  true,
		Timeout:        10 * time.Minute,
	}
	if opts.RemotePath == "" {
		opts.RemotePath = "/opt/newapi/" + req.InstanceName
	}
	opts.EnvVars["INSTANCE_PORT"] = strconv.Itoa(req.Port)
	if req.DBPassword != "" {
		opts.EnvVars["DB_PASSWORD"] = req.DBPassword
	}
	if req.SessionSecret != "" {
		opts.EnvVars["SESSION_SECRET"] = req.SessionSecret
	}
	if req.CryptoSecret != "" {
		opts.EnvVars["CRYPTO_SECRET"] = req.CryptoSecret
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()

	if err := d.Deploy(ctx, opts, cb); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "logs": logs})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "deployed", "logs": logs})
}

func writeComposeTemplate(req deployRequest) (string, error) {
	dir, err := os.MkdirTemp("", "newapi-deploy-*")
	if err != nil {
		return "", err
	}
	content := fmt.Sprintf(`services:
  newapi:
    image: calciumion/new-api-horizon:latest
    container_name: %s
    ports:
      - "%d:3000"
    environment:
      PORT: 3000
      SQL_DSN: ${SQL_DSN}
      REDIS_CONN_STRING: ${REDIS_CONN_STRING}
      SESSION_SECRET: ${SESSION_SECRET}
      CRYPTO_SECRET: ${CRYPTO_SECRET}
      MEMORY_CACHE_ENABLED: "true"
      SYNC_FREQUENCY: "60"
      BATCH_UPDATE_ENABLED: "true"
      BATCH_UPDATE_INTERVAL: "1"
      REDIS_POOL_SIZE: "2000"
      STREAM_OPTIMIZATION_ENABLED: "true"
      MAX_CONCURRENT_REQUESTS: "10000"
      HTTP2_ENABLED: "true"
    restart: unless-stopped
`, req.InstanceName, req.Port)
	path := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return path, nil
}

func (h *Handler) getStrategy(c *gin.Context) {
	h.strategyMu.RLock()
	defer h.strategyMu.RUnlock()
	c.JSON(http.StatusOK, h.strategy)
}

func (h *Handler) setStrategy(c *gin.Context) {
	var patch updater.Config
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.strategyMu.Lock()
	if patch.CronExpression != "" {
		h.strategy.CronExpression = patch.CronExpression
	}
	h.strategy.EnableAutoUpdate = patch.EnableAutoUpdate
	h.strategyMu.Unlock()
	c.JSON(http.StatusOK, gin.H{"message": "saved"})
}

func (h *Handler) getHistory(c *gin.Context) {
	h.tasksMu.Lock()
	defer h.tasksMu.Unlock()
	list := make([]*models.UpdateTask, len(h.tasks))
	copy(list, h.tasks)
	c.JSON(http.StatusOK, list)
}

func (h *Handler) checkUpdate(c *gin.Context) {
	h.strategyMu.RLock()
	image := h.strategy.ImageName
	h.strategyMu.RUnlock()
	if image == "" {
		image = "calciumion/new-api-horizon"
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	latest, err := h.updater.GetLatestVersion(ctx)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "image": image})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"image":         image,
		"current":       h.strategy.CurrentVersion,
		"latest":        latest,
		"update_needed": latest != "" && latest != h.strategy.CurrentVersion,
		"checked_at":    time.Now(),
	})
}

func (h *Handler) triggerUpdate(c *gin.Context) {
	var req struct {
		Version string `json:"version"`
	}
	_ = c.ShouldBindJSON(&req)

	h.strategyMu.RLock()
	to := req.Version
	if to == "" {
		to = "latest"
	}
	task := &models.UpdateTask{
		FromVersion: h.strategy.CurrentVersion,
		ToVersion:   to,
		Strategy:    "rolling",
		Status:      "pending",
		CreatedAt:   time.Now(),
	}
	h.strategyMu.RUnlock()

	h.tasksMu.Lock()
	task.ID = uint(len(h.tasks) + 1)
	h.tasks = append(h.tasks, task)
	h.tasksMu.Unlock()

	c.JSON(http.StatusAccepted, gin.H{"task": task})
}

func (h *Handler) getProgress(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	h.tasksMu.Lock()
	defer h.tasksMu.Unlock()
	for _, t := range h.tasks {
		if t.ID == id {
			c.JSON(http.StatusOK, t)
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
}

func (h *Handler) rollback(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	h.tasksMu.Lock()
	defer h.tasksMu.Unlock()
	for _, t := range h.tasks {
		if t.ID == id {
			t.Status = "rollback"
			now := time.Now()
			t.CompletedAt = &now
			c.JSON(http.StatusOK, gin.H{"message": "rollback requested", "task": t})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// websocket 推送服务器实时状态
func (h *Handler) websocket(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		servers := h.store.List()
		type stat struct {
			ID          uint    `json:"id"`
			Name        string  `json:"name"`
			Status      string  `json:"status"`
			CPU         float64 `json:"cpu"`
			Memory      float64 `json:"memory"`
			Connections int     `json:"connections"`
			QPS         float64 `json:"qps"`
			LatencyP95  int64   `json:"latency_p95"`
			HealthScore float64 `json:"health_score"`
		}
		payload := make([]stat, 0, len(servers))
		for _, s := range servers {
			payload = append(payload, stat{
				ID: s.ID, Name: s.Name, Status: s.Status,
				HealthScore: 100,
			})
		}
		if err := conn.WriteJSON(gin.H{"servers": payload, "timestamp": time.Now()}); err != nil {
			return
		}
	}
}

func parseID(c *gin.Context) (uint, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return 0, false
	}
	return uint(v), true
}
