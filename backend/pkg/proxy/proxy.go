package proxy

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"newapi-lb/pkg/loadbalancer"
)

// Backend 代理后端实例
type Backend struct {
	id        string
	address   string
	healthy   atomic.Bool
	active    atomic.Int64
	total     atomic.Uint64
	metricsMu sync.RWMutex
	metrics   *loadbalancer.ServerMetrics
}

func NewBackend(id, address string) *Backend {
	b := &Backend{id: id, address: address}
	b.healthy.Store(true)
	b.metrics = &loadbalancer.ServerMetrics{Timestamp: time.Now()}
	return b
}

func (b *Backend) GetID() string        { return b.id }
func (b *Backend) GetAddress() string   { return b.address }
func (b *Backend) IsHealthy() bool      { return b.healthy.Load() }
func (b *Backend) SetHealthy(v bool)    { b.healthy.Store(v) }

func (b *Backend) GetMetrics() *loadbalancer.ServerMetrics {
	b.metricsMu.RLock()
	defer b.metricsMu.RUnlock()
	return b.metrics
}

func (b *Backend) SetMetrics(m *loadbalancer.ServerMetrics) {
	b.metricsMu.Lock()
	b.metrics = m
	b.metricsMu.Unlock()
}

func (b *Backend) IncrementConnections()      { b.active.Add(1); b.total.Add(1) }
func (b *Backend) DecrementConnections()      { b.active.Add(-1) }
func (b *Backend) GetActiveConnections() int64 { return b.active.Load() }
func (b *Backend) GetTotalRequests() uint64   { return b.total.Load() }

// proxyEntry 每个后端一个反向代理
type proxyEntry struct {
	target *url.URL
	proxy  *httputil.ReverseProxy
}

// Server 负载均衡代理服务器
type Server struct {
	alg      *loadbalancer.WeightedLeastConnectionsAlgorithm
	backends map[string]*Backend
	entries  map[string]*proxyEntry
	mu       sync.RWMutex

	addr string
	srv  *http.Server

	requests atomic.Uint64
	errors   atomic.Uint64
}

// New 创建代理服务器
func New(listenAddr string, initial []string) (*Server, error) {
	s := &Server{
		backends: make(map[string]*Backend),
		entries:  make(map[string]*proxyEntry),
		addr:     listenAddr,
	}

	var servers []loadbalancer.BackendServer
	for i, addr := range initial {
		b := NewBackend(fmt.Sprintf("instance-%d", i+1), addr)
		if err := s.addBackend(b); err != nil {
			return nil, err
		}
		servers = append(servers, b)
	}

	s.alg = loadbalancer.NewWeightedLeastConnectionsAlgorithm(servers, loadbalancer.DefaultConfig())

	s.srv = &http.Server{
		Addr:              listenAddr,
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	return s, nil
}

func (s *Server) addBackend(b *Backend) error {
	target, err := url.Parse("http://" + b.address)
	if err != nil {
		return fmt.Errorf("invalid backend address %s: %w", b.address, err)
	}

	rp := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host
			req.Header.Set("X-Forwarded-Host", req.Host)
			req.Header.Set("X-LB-Backend", b.id)
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns:          1000,
			MaxIdleConnsPerHost:   200,
			MaxConnsPerHost:       0,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ForceAttemptHTTP2:     true,
			DisableCompression:    false,
		},
		// 关闭缓冲以支持 SSE 流式响应
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.errors.Add(1)
			b.healthy.Store(false)
			log.Printf("[proxy] backend %s (%s) error: %v", b.id, b.address, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			w.Write([]byte(`{"error":{"type":"backend_unavailable","message":"all upstream instances failed"}}`))
		},
	}

	s.mu.Lock()
	s.backends[b.id] = b
	s.entries[b.id] = &proxyEntry{target: target, proxy: rp}
	s.mu.Unlock()
	return nil
}

// ServeHTTP 选择后端并转发
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.requests.Add(1)

	const maxAttempts = 2
	var lastErr error

	for attempt := 0; attempt < maxAttempts; attempt++ {
		backend, err := s.alg.SelectServer()
		if err != nil {
			lastErr = err
			break
		}

		b := s.lookupBackend(backend.GetID())
		if b == nil {
			lastErr = fmt.Errorf("backend %s not found", backend.GetID())
			continue
		}

		entry := s.lookupEntry(b.id)
		if entry == nil {
			lastErr = fmt.Errorf("proxy entry %s not found", b.id)
			continue
		}

		entry.proxy.ServeHTTP(w, r)
		s.alg.ReleaseServer(backend)
		return
	}

	s.errors.Add(1)
	log.Printf("[proxy] no available backend: %v", lastErr)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	w.Write([]byte(`{"error":{"type":"no_healthy_backend","message":"no healthy upstream instance available"}}`))
}

func (s *Server) lookupBackend(id string) *Backend {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.backends[id]
}

func (s *Server) lookupEntry(id string) *proxyEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.entries[id]
}

// UpdateMetrics 更新后端指标（由监控采集器调用）
func (s *Server) UpdateMetrics(id string, cpu, memory float64, latency time.Duration) {
	b := s.lookupBackend(id)
	if b == nil {
		return
	}
	b.SetMetrics(&loadbalancer.ServerMetrics{
		CPUUsage:          cpu,
		MemoryUsage:       memory,
		ActiveConnections: b.GetActiveConnections(),
		Latency:           latency,
		Timestamp:         time.Now(),
	})
}

// AddInstance 动态添加实例
func (s *Server) AddInstance(id, address string) error {
	if s.lookupBackend(id) != nil {
		return fmt.Errorf("backend %s already exists", id)
	}
	b := NewBackend(id, address)
	if err := s.addBackend(b); err != nil {
		return err
	}
	s.alg.AddServer(b)
	return nil
}

// RemoveInstance 移除实例
func (s *Server) RemoveInstance(id string) {
	s.mu.Lock()
	delete(s.backends, id)
	delete(s.entries, id)
	s.mu.Unlock()
	s.alg.RemoveServer(id)
}

// Stats 代理统计
type Stats struct {
	Address        string    `json:"address"`
	TotalRequests  uint64    `json:"total_requests"`
	TotalErrors    uint64    `json:"total_errors"`
	BackendCount   int       `json:"backend_count"`
	HealthyCount   int       `json:"healthy_count"`
	Timestamp      time.Time `json:"timestamp"`
}

func (s *Server) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	healthy := 0
	for _, b := range s.backends {
		if b.IsHealthy() {
			healthy++
		}
	}

	return Stats{
		Address:       s.addr,
		TotalRequests: s.requests.Load(),
		TotalErrors:   s.errors.Load(),
		BackendCount:  len(s.backends),
		HealthyCount:  healthy,
		Timestamp:     time.Now(),
	}
}

// ListenAndServe 启动代理
func (s *Server) ListenAndServe() error {
	log.Printf("[proxy] load balancer listening on %s with %d backends", s.addr, len(s.backends))
	return s.srv.ListenAndServe()
}

// Shutdown 优雅关闭
func (s *Server) Shutdown(ctx context.Context) error {
	s.alg.Stop()
	return s.srv.Shutdown(ctx)
}
