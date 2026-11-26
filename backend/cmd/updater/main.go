package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"newapi-lb/pkg/updater"

	"go.uber.org/zap"
)

var (
	configFile = flag.String("config", "", "配置文件路径")
	check      = flag.Bool("check", false, "仅检查最新版本")
	update     = flag.Bool("update", false, "立即执行更新")
	daemon     = flag.Bool("daemon", false, "守护进程模式")
)

func main() {
	flag.Parse()

	// 初始化日志
	logger, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化日志失败: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	// 加载配置
	var config *updater.Config
	if *configFile != "" {
		// 从配置文件加载（需要实现）
		logger.Info("从配置文件加载", zap.String("file", *configFile))
		config = updater.DefaultConfig()
	} else {
		// 从环境变量加载
		logger.Info("从环境变量加载配置")
		config = updater.LoadConfigFromEnv()
	}

	// 创建更新器
	u := updater.NewUpdater(config, logger)

	ctx := context.Background()

	// 仅检查版本
	if *check {
		latestVersion, err := u.GetLatestVersion(ctx)
		if err != nil {
			logger.Fatal("检查版本失败", zap.Error(err))
		}

		logger.Info("版本信息",
			zap.String("current", config.CurrentVersion),
			zap.String("latest", latestVersion))

		if latestVersion != config.CurrentVersion {
			fmt.Printf("发现新版本: %s -> %s\n", config.CurrentVersion, latestVersion)
			os.Exit(0)
		}

		fmt.Println("已是最新版本")
		os.Exit(0)
	}

	// 立即执行更新
	if *update {
		logger.Info("开始手动更新")
		if err := u.CheckAndUpdate(ctx); err != nil {
			logger.Fatal("更新失败", zap.Error(err))
		}
		logger.Info("更新完成")
		os.Exit(0)
	}

	// 守护进程模式
	if *daemon {
		logger.Info("启动守护进程模式")

		if err := u.Start(); err != nil {
			logger.Fatal("启动更新器失败", zap.Error(err))
		}

		// 等待信号
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

		logger.Info("更新器正在运行",
			zap.String("cron", config.CronExpression),
			zap.Bool("auto_update", config.EnableAutoUpdate))

		sig := <-sigChan
		logger.Info("收到信号，准备退出", zap.String("signal", sig.String()))

		u.Stop()
		logger.Info("更新器已停止")
		os.Exit(0)
	}

	// 默认：显示帮助
	flag.Usage()
	os.Exit(1)
}
