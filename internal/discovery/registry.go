// Package discovery 基于 etcd 实现服务注册、服务发现与 gRPC 客户端负载均衡。
package discovery

import (
	"context"
	"fmt"
	"sync"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// ServicePrefix 服务实例的 etcd key 前缀：/services/{服务名}/{版本}/{地址}
func ServicePrefix(service, version string) string {
	return fmt.Sprintf("/services/%s/%s/", service, version)
}

// Registry 服务注册器：写入带租约的实例 key，并后台续租。
// 实例宕机时租约过期，key 自动删除，网关侧 watch 到变更即摘除流量。
type Registry struct {
	client *clientv3.Client
	mu     sync.Mutex
	leases map[string]clientv3.LeaseID
}

func NewRegistry(cfg config.EtcdConfig) (*Registry, error) {
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   cfg.Endpoints,
		DialTimeout: cfg.DialTimeout.D(),
	})
	if err != nil {
		return nil, fmt.Errorf("connect etcd: %w", err)
	}
	return &Registry{client: cli, leases: make(map[string]clientv3.LeaseID)}, nil
}

// Register 注册一个服务实例。ttl 为租约秒数，需大于 keepalive 间隔。
func (r *Registry) Register(ctx context.Context, service, version, addr string, ttl int64) error {
	key := ServicePrefix(service, version) + addr
	lease, err := r.client.Grant(ctx, ttl)
	if err != nil {
		return fmt.Errorf("grant lease: %w", err)
	}
	if _, err := r.client.Put(ctx, key, addr, clientv3.WithLease(lease.ID)); err != nil {
		return fmt.Errorf("register key: %w", err)
	}
	ch, err := r.client.KeepAlive(ctx, lease.ID)
	if err != nil {
		return fmt.Errorf("keepalive: %w", err)
	}
	// 必须持续消费 keepalive 响应，否则客户端会停止续租。
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					return
				}
			}
		}
	}()
	r.mu.Lock()
	r.leases[key] = lease.ID
	r.mu.Unlock()
	return nil
}

// Close 主动撤销租约并关闭 etcd 连接，用于优雅退出。
func (r *Registry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, id := range r.leases {
		_, _ = r.client.Revoke(context.Background(), id)
		delete(r.leases, key)
	}
	return r.client.Close()
}
