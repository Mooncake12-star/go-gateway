package discovery

import (
	"context"
	"strings"
	"sync"

	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc/resolver"
)

const Scheme = "etcd"

// etcdBuilder 让 grpc.NewClient("etcd:///user-service/1.0.0") 走自定义解析逻辑。
type etcdBuilder struct {
	client *clientv3.Client
}

func (b *etcdBuilder) Scheme() string { return Scheme }

func (b *etcdBuilder) Build(target resolver.Target, cc resolver.ClientConn, _ resolver.BuildOptions) (resolver.Resolver, error) {
	// Endpoint 形如 "user-service/1.0.0"，缺省版本为 1.0.0。
	parts := strings.Split(target.Endpoint(), "/")
	service, version := parts[0], "1.0.0"
	if len(parts) > 1 && parts[1] != "" {
		version = parts[1]
	}
	r := &etcdResolver{
		client:    b.client,
		cc:        cc,
		prefix:    ServicePrefix(service, version),
		instances: make(map[string]struct{}),
		ctx:       context.Background(),
	}
	go r.watch()
	return r, nil
}

// etcdResolver 维护一份实例集合，首次全量拉取 + 后续增量 watch。
type etcdResolver struct {
	client    *clientv3.Client
	cc        resolver.ClientConn
	prefix    string
	instances map[string]struct{}
	mu        sync.Mutex
	ctx       context.Context
}

func (r *etcdResolver) watch() {
	resp, err := r.client.Get(r.ctx, r.prefix, clientv3.WithPrefix())
	if err == nil {
		r.mu.Lock()
		for _, kv := range resp.Kvs {
			r.instances[string(kv.Key)] = struct{}{}
		}
		r.flushLocked()
		r.mu.Unlock()
	}

	ch := r.client.Watch(r.ctx, r.prefix, clientv3.WithPrefix())
	for wresp := range ch {
		if wresp.Err() != nil {
			continue
		}
		r.mu.Lock()
		for _, ev := range wresp.Events {
			key := string(ev.Kv.Key)
			if ev.Type == clientv3.EventTypeDelete {
				delete(r.instances, key)
			} else {
				r.instances[key] = struct{}{}
			}
		}
		r.flushLocked()
		r.mu.Unlock()
	}
}

func (r *etcdResolver) flushLocked() {
	addrs := make([]resolver.Address, 0, len(r.instances))
	for key := range r.instances {
		addrs = append(addrs, resolver.Address{Addr: strings.TrimPrefix(key, r.prefix)})
	}
	// 配合 round_robin 策略，新增/摘除实例无需重启网关。
	r.cc.UpdateState(resolver.State{Addresses: addrs})
}

// ResolveNow 由 gRPC 主动触发，本实现持续 watch etcd，无需额外处理。
func (r *etcdResolver) ResolveNow(resolver.ResolveNowOptions) {}

func (r *etcdResolver) Close() {}
