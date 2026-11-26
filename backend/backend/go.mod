module newapi-lb

go 1.22

require (
	github.com/docker/docker v27.5.1+incompatible
	github.com/gin-contrib/cors v1.7.2
	github.com/gin-contrib/pprof v1.5.0
	github.com/gin-gonic/gin v1.10.0
	github.com/gorilla/websocket v1.5.3
	github.com/joho/godotenv v1.5.1
	github.com/pkg/sftp v1.13.7
	github.com/prometheus/client_golang v1.20.5
	github.com/robfig/cron/v3 v3.0.1
	go.uber.org/zap v1.27.0
	golang.org/x/crypto v0.31.0
	golang.org/x/time v0.8.0
	gorm.io/driver/postgres v1.5.11
	gorm.io/gorm v1.25.12
)
