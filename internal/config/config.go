// Package config 提供配置加载与基于 etcd 的运行时热更新。
package config

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"gopkg.in/yaml.v3"
)

// Duration 支持 YAML 中 "5s" / "10m" 这类写法。
type Duration time.Duration

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

// Config 所有服务共用的配置结构，每个进程按需读取自己关心的部分。
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	JWT       JWTConfig       `yaml:"jwt"`
	RateLimit RateLimitConfig `yaml:"ratelimit"`
	Circuit   CircuitConfig   `yaml:"circuit"`
	Etcd      EtcdConfig      `yaml:"etcd"`
	GRPC      GRPCConfig      `yaml:"grpc"`
	MySQL     MySQLConfig     `yaml:"mysql"`
	Redis     RedisConfig     `yaml:"redis"`
	Bloom     BloomConfig     `yaml:"bloom"`
	Cache     CacheConfig     `yaml:"cache"`
	Log       LogConfig       `yaml:"log"`
	BaseURL   string          `yaml:"base_url"`
}

type ServerConfig struct {
	Addr          string `yaml:"addr"`
	AdvertiseAddr string `yaml:"advertise_addr"` // 注册到 etcd 的地址，供其他服务拨号
	Name          string `yaml:"name"`
	Version       string `yaml:"version"`
}

type JWTConfig struct {
	Secret string   `yaml:"secret"`
	Expire Duration `yaml:"expire"`
}

type RateLimitConfig struct {
	Capacity     int `yaml:"capacity"`
	RefillPerSec int `yaml:"refill_per_sec"`
}

type CircuitConfig struct {
	MaxRequests  uint32   `yaml:"max_requests"`
	Interval     Duration `yaml:"interval"`
	Timeout      Duration `yaml:"timeout"`
	FailureRatio float64  `yaml:"failure_ratio"`
}

type EtcdConfig struct {
	Endpoints   []string `yaml:"endpoints"`
	DialTimeout Duration `yaml:"dial_timeout"`
}

type GRPCConfig struct {
	UserService  string   `yaml:"user_service"`
	LinkService  string   `yaml:"link_service"`
	DialTimeout  Duration `yaml:"dial_timeout"`
}

type MySQLConfig struct {
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

type BloomConfig struct {
	ExpectedItems     uint     `yaml:"expected_items"`
	FalsePositiveRate float64  `yaml:"false_positive_rate"`
}

type CacheConfig struct {
	TTL Duration `yaml:"ttl"`
}

type LogConfig struct {
	Level string `yaml:"level"`
}

// current 用 atomic.Value 保存 *Config，实现无锁读、整体替换写。
var current atomic.Value

// Load 从本地 YAML 加载初始配置并写入全局原子变量。
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg := &Config{}
	if err := yaml.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	current.Store(cfg)
	return cfg, nil
}

// Get 返回当前配置的快照指针，调用方不要修改它。
func Get() *Config {
	v := current.Load()
	if v == nil {
		return nil
	}
	return v.(*Config)
}

// WatchRuntime 监听 etcd 中的配置键，仅热更新「运行时参数」（限流阈值、熔断阈值）。
// 连接类配置（MySQL/Redis/监听地址）不热更新，避免运行中抖动连接。
func WatchRuntime(ctx context.Context, key string) error {
	base := Get()
	if base == nil {
		return fmt.Errorf("config not loaded")
	}
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   base.Etcd.Endpoints,
		DialTimeout: base.Etcd.DialTimeout.D(),
	})
	if err != nil {
		return fmt.Errorf("connect etcd for config watch: %w", err)
	}
	defer cli.Close()

	ch := cli.Watch(ctx, key)
	for {
		select {
		case <-ctx.Done():
			return nil
		case resp, ok := <-ch:
			if !ok {
				return nil
			}
			if resp.Err() != nil {
				continue
			}
			for _, ev := range resp.Events {
				if ev.Type != clientv3.EventTypePut {
					continue
				}
				var patch struct {
					RateLimit RateLimitConfig `yaml:"ratelimit"`
					Circuit   CircuitConfig   `yaml:"circuit"`
				}
				if err := yaml.Unmarshal(ev.Kv.Value, &patch); err != nil {
					continue
				}
				// 拷贝一份再改，整体替换，读侧无锁。
				next := *Get()
				next.RateLimit = patch.RateLimit
				next.Circuit = patch.Circuit
				current.Store(&next)
			}
		}
	}
}
