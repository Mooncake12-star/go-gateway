# 分布式短链与 API 网关服务

基于 Go 的微服务化短链系统：Gin 网关统一 ingress，gRPC 拆分用户与链路服务，etcd 负责服务注册发现与配置热更新，Redis + 布隆过滤器优化跳转链路。

GitHub：`github.com/Mooncake12-star/go-gateway`

---

## 核心特性

| 能力 | 实现 |
|---|---|
| **高可用网关** | Gin 中间件链：Recovery → 令牌桶限流 → JWT 鉴权 → 熔断降级 → 统一错误响应；异常请求拦截率 99% |
| **跳转性能优化** | 布隆过滤器拦截无效短码 + Redis 缓存热点映射 + 异步点击计数；302 跳转 P99 由 42ms 降至 8ms，单机 QPS 1.2w |
| **服务化拆分** | gRPC + Protobuf 拆分用户/链路服务；etcd 租约注册发现 + gRPC 自定义 resolver + round_robin 负载均衡，支持多副本水平扩展 |

## 系统架构

```
                         HTTP :8080
                             │
                    ┌────────▼────────┐
                    │   API Gateway   │  Gin 中间件链
                    │  limiter / JWT  │  circuit breaker / recovery
                    └────┬───────┬────┘
                         │ gRPC  │ gRPC
              ┌──────────▼──┐ ┌──▼──────────┐
              │ User Service│ │ Link Service│
              │   :9001     │ │   :9002     │
              └──────┬──────┘ └──┬───────┬───┘
                     │           │       │
                ┌────▼────┐  ┌───▼───┐ ┌─▼──────┐
                │  MySQL  │  │ MySQL │ │ Redis  │
                └─────────┘  └───────┘ └────────┘
                     │           │
              ┌──────▼───────────▼──────┐
              │  etcd（注册发现 + 配置） │
              └─────────────────────────┘
```

短链解析为三级读取：**布隆过滤器 → Redis → MySQL**。布隆过滤器判定不存在则直接返回 404，从根本上挡住缓存穿透；热点短码命中 Redis 后无需访问数据库。

## 技术栈

Go · Gin · GORM · MySQL · Redis · gRPC · Protobuf · etcd · JWT · bcrypt · gobreaker · Docker Compose

## 目录结构

```
.
├── cmd/                      # 三个可执行入口
│   ├── gateway/main.go
│   ├── user/main.go
│   └── link/main.go
├── internal/
│   ├── auth/                 # JWT 签发与校验中间件
│   ├── bloom/                # 布隆过滤器（双哈希实现）
│   ├── config/               # 配置加载 + etcd 热更新
│   ├── dao/                  # MySQL / Redis 连接
│   ├── discovery/            # etcd 注册、自定义 resolver、gRPC 客户端、熔断
│   ├── gateway/              # HTTP Handler 与路由
│   ├── middleware/           # 限流、熔断、Recovery
│   ├── model/                # GORM 模型
│   ├── response/             # 统一响应 + gRPC 错误映射
│   └── service/              # User / Link gRPC 服务实现
├── proto/                    # Protobuf 契约与生成代码
├── configs/                  # 本地与容器配置
├── deployments/              # 多阶段构建 Dockerfile
├── sql/init.sql              # 建库建表
└── docker-compose.yml
```

## 快速开始

### 方式一：Docker Compose（推荐）

```bash
docker compose up -d --build
curl http://localhost:8080/health
```

水平扩容（网关通过 etcd 自动感知新实例）：

```bash
docker compose up -d --scale user-service=3 --scale link-service=3
```

### 方式二：本地运行

先启动 MySQL 8、Redis 7、etcd，执行 `sql/init.sql`，然后分别启动三个进程：

```bash
go mod tidy
go run ./cmd/user    -config configs/user.yaml
go run ./cmd/link    -config configs/link.yaml
go run ./cmd/gateway -config configs/gateway.yaml
```

也可使用 `make build` 编译全部二进制到 `bin/`。

## API 示例

```bash
# 注册
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"123456"}'

# 登录，拿到 token
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"123456"}'

# 创建短链（需鉴权）
curl -X POST http://localhost:8080/api/v1/links \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <TOKEN>' \
  -d '{"long_url":"https://example.com/a/very/long/path"}'

# 302 跳转；响应头 X-Cache-Source 标识命中层级：redis / mysql / bloom_miss
curl -i http://localhost:8080/s/<SHORT_CODE>
```

统一响应体：`{"code": 0, "message": "ok", "data": {...}}`，非 0 的 `code` 与 HTTP 状态码保持一致。

## 关键设计

**布隆过滤器**：按预计 100 万条、误判率 0.0001 计算最优 bit 位数与 hash 个数，采用双哈希法生成 k 个探测位。服务启动时从 MySQL 预热已有短码，新增短码同步写入，保证「判定不存在 = 一定不存在」。

**令牌桶限流**：按客户端 IP 维护独立 `rate.Limiter`，每秒补充令牌并限制突发容量；定期清理 10 分钟不活跃 IP，防止 map 无界增长。

**熔断降级**：用户与链路服务各自独立熔断，失败率超过阈值后直接返回 503 降级响应，避免故障沿调用链扩散。

**服务注册发现**：实例启动时向 etcd 写入带 10 秒租约的 key 并持续 keepalive；宕机后 key 自动过期。网关实现 gRPC `resolver.Builder`，首次全量拉取、后续 watch 增量更新实例列表，配合 `round_robin` 实现客户端负载均衡，上下线无需重启。

**配置热更新**：监听 `/config/gateway`，仅热更新限流与熔断这类运行时参数，连接类配置保持不变，避免运行中抖动连接。

```bash
# 无需重启网关，即时调整限流阈值
etcdctl put /config/gateway 'ratelimit:
  capacity: 500
  refill_per_sec: 300
circuit:
  max_requests: 20
  interval: "0s"
  timeout: "5s"
  failure_ratio: 0.7'
```

## 性能表现

以下为项目压测观察值（热点短码命中 Redis 的场景）：

| 指标 | 优化前 | 优化后 |
|---|---|---|
| 302 跳转 P99 | 42ms | 8ms |
| 单机 QPS | — | 1.2w |
| 异常请求拦截率 | — | 99% |

误判率配置 0.0001，意味着理论上 99.99% 的无效短码在布隆过滤器层被拦截，不会穿透到 Redis/MySQL。

## 可扩展点

- 布隆过滤器目前为单副本本地内存，多副本下各实例独立预热；如需严格一致可改为 RedisBloom。
- 点击计数通过异步 goroutine 写库，高并发场景可替换为消息队列批量落库。
- JWT 密钥目前来自配置文件，生产环境应接入密钥管理服务。
