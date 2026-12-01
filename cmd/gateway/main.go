package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/discovery"
	"github.com/Mooncake12-star/go-gateway/internal/gateway"
	"github.com/Mooncake12-star/go-gateway/internal/middleware"
	"github.com/gin-gonic/gin"
)

func main() {
	configPath := flag.String("config", "configs/gateway.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	gin.SetMode(gin.ReleaseMode)

	clients, err := discovery.NewClientManager(cfg)
	if err != nil {
		log.Fatalf("init grpc clients: %v", err)
	}
	defer clients.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// etcd 配置热更新：限流阈值与熔断阈值变更后即时生效。
	go func() {
		if err := config.WatchRuntime(ctx, "/config/gateway"); err != nil {
			log.Printf("[config] watch stopped: %v", err)
		}
	}()

	limiter := middleware.NewRateLimiter()
	limiter.StartCleanup(ctx, time.Minute)

	router := gateway.NewRouter(gateway.NewHandler(clients), cfg, limiter)
	srv := &http.Server{Addr: cfg.Server.Addr, Handler: router}

	go func() {
		log.Printf("[gateway] listening on %s", cfg.Server.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("[gateway] serve error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("[gateway] shutting down")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}
