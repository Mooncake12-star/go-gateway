package discovery

import (
	"fmt"
	"log"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"github.com/sony/gobreaker"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/resolver"
)

// ClientManager 持有网关到下游服务的 gRPC 连接与各自的熔断器。
type ClientManager struct {
	conns    map[string]*grpc.ClientConn
	breakers map[string]*gobreaker.CircuitBreaker
	etcd     *clientv3.Client
}

func NewClientManager(cfg *config.Config) (*ClientManager, error) {
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   cfg.Etcd.Endpoints,
		DialTimeout: cfg.Etcd.DialTimeout.D(),
	})
	if err != nil {
		return nil, fmt.Errorf("connect etcd: %w", err)
	}
	resolver.Register(&etcdBuilder{client: cli})

	m := &ClientManager{
		conns:    make(map[string]*grpc.ClientConn),
		breakers: make(map[string]*gobreaker.CircuitBreaker),
		etcd:     cli,
	}
	targets := map[string]string{
		"user": cfg.GRPC.UserService,
		"link": cfg.GRPC.LinkService,
	}
	for name, svc := range targets {
		if svc == "" {
			continue
		}
		// etcd scheme 由自定义 resolver 解析实例列表，round_robin 做客户端负载均衡。
		conn, err := grpc.NewClient(
			fmt.Sprintf("%s:///%s/1.0.0", Scheme, svc),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithDefaultServiceConfig(`{"loadBalancingPolicy":"round_robin"}`),
		)
		if err != nil {
			cli.Close()
			return nil, fmt.Errorf("create grpc client %s: %w", name, err)
		}
		m.conns[name] = conn
		m.breakers[name] = newBreaker(name, cfg.Circuit)
	}
	return m, nil
}

// newBreaker 失败率超过阈值后打开熔断器，timeout 后进入半开探测。
func newBreaker(name string, cfg config.CircuitConfig) *gobreaker.CircuitBreaker {
	return gobreaker.NewCircuitBreaker(gobreaker.Settings{
		Name:        name,
		MaxRequests: cfg.MaxRequests,
		Interval:    cfg.Interval.D(),
		Timeout:     cfg.Timeout.D(),
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			if counts.Requests < 5 {
				return false
			}
			return float64(counts.TotalFailures)/float64(counts.Requests) >= cfg.FailureRatio
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			log.Printf("[circuit] %s: %s -> %s", name, from, to)
		},
	})
}

func (m *ClientManager) UserClient() pb.UserServiceClient { return pb.NewUserServiceClient(m.conns["user"]) }
func (m *ClientManager) LinkClient() pb.LinkServiceClient { return pb.NewLinkServiceClient(m.conns["link"]) }

func (m *ClientManager) Breaker(name string) *gobreaker.CircuitBreaker { return m.breakers[name] }

func (m *ClientManager) Close() error {
	for _, c := range m.conns {
		_ = c.Close()
	}
	return m.etcd.Close()
}
