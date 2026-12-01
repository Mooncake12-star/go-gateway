package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/Mooncake12-star/go-gateway/internal/bloom"
	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/dao"
	"github.com/Mooncake12-star/go-gateway/internal/discovery"
	"github.com/Mooncake12-star/go-gateway/internal/model"
	"github.com/Mooncake12-star/go-gateway/internal/service"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"google.golang.org/grpc"
)

func main() {
	configPath := flag.String("config", "configs/link.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	db, err := dao.InitMySQL(cfg.MySQL)
	if err != nil {
		log.Fatalf("init mysql: %v", err)
	}
	if err := db.AutoMigrate(&model.Link{}); err != nil {
		log.Fatalf("auto migrate: %v", err)
	}
	rdb, err := dao.InitRedis(cfg.Redis)
	if err != nil {
		log.Fatalf("init redis: %v", err)
	}

	filter := bloom.New(cfg.Bloom.ExpectedItems, cfg.Bloom.FalsePositiveRate)
	linkSvc := service.NewLinkService(db, rdb, filter, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 预热完成后再注册服务，保证上线即具备完整拦截能力。
	if err := linkSvc.WarmUp(ctx); err != nil {
		log.Fatalf("warm up bloom filter: %v", err)
	}

	reg, err := discovery.NewRegistry(cfg.Etcd)
	if err != nil {
		log.Fatalf("init etcd registry: %v", err)
	}
	defer reg.Close()

	addr := cfg.Server.AdvertiseAddr
	if addr == "" {
		addr = cfg.Server.Addr
	}
	if err := reg.Register(ctx, cfg.Server.Name, cfg.Server.Version, addr, 10); err != nil {
		log.Fatalf("register service: %v", err)
	}

	lis, err := net.Listen("tcp", cfg.Server.Addr)
	if err != nil {
		log.Fatalf("listen %s: %v", cfg.Server.Addr, err)
	}
	grpcServer := grpc.NewServer()
	pb.RegisterLinkServiceServer(grpcServer, linkSvc)

	go func() {
		log.Printf("[link-service] listening on %s (advertise %s)", cfg.Server.Addr, addr)
		if err := grpcServer.Serve(lis); err != nil {
			log.Printf("[link-service] serve error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("[link-service] shutting down")
	cancel()
	grpcServer.GracefulStop()
}
