package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/dao"
	"github.com/Mooncake12-star/go-gateway/internal/discovery"
	"github.com/Mooncake12-star/go-gateway/internal/model"
	"github.com/Mooncake12-star/go-gateway/internal/service"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"google.golang.org/grpc"
)

func main() {
	configPath := flag.String("config", "configs/user.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	db, err := dao.InitMySQL(cfg.MySQL)
	if err != nil {
		log.Fatalf("init mysql: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		log.Fatalf("auto migrate: %v", err)
	}

	reg, err := discovery.NewRegistry(cfg.Etcd)
	if err != nil {
		log.Fatalf("init etcd registry: %v", err)
	}
	defer reg.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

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
	pb.RegisterUserServiceServer(grpcServer, service.NewUserService(db, cfg))

	go func() {
		log.Printf("[user-service] listening on %s (advertise %s)", cfg.Server.Addr, addr)
		if err := grpcServer.Serve(lis); err != nil {
			log.Printf("[user-service] serve error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("[user-service] shutting down")
	cancel() // 停止续租，etcd key 随即过期，网关自动摘除该实例
	grpcServer.GracefulStop()
}
