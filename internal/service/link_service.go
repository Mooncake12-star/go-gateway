package service

import (
	"context"
	"errors"
	"math/rand"
	"strings"

	"github.com/Mooncake12-star/go-gateway/internal/bloom"
	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/model"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

type LinkService struct {
	pb.UnimplementedLinkServiceServer
	db     *gorm.DB
	rdb    *redis.Client
	filter *bloom.Filter
	cfg    *config.Config
}

func NewLinkService(db *gorm.DB, rdb *redis.Client, filter *bloom.Filter, cfg *config.Config) *LinkService {
	return &LinkService{db: db, rdb: rdb, filter: filter, cfg: cfg}
}

// WarmUp 启动时把库中已有短码灌入布隆过滤器，避免重启后把有效短码误判为不存在。
func (s *LinkService) WarmUp(ctx context.Context) error {
	var codes []string
	if err := s.db.WithContext(ctx).Model(&model.Link{}).Pluck("short_code", &codes).Error; err != nil {
		return err
	}
	for _, code := range codes {
		s.filter.Add(code)
	}
	return nil
}

func genCode(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[rand.Intn(len(alphabet))]
	}
	return string(b)
}

func (s *LinkService) CreateShortLink(ctx context.Context, req *pb.CreateShortLinkRequest) (*pb.CreateShortLinkResponse, error) {
	longURL := strings.TrimSpace(req.GetLongUrl())
	if longURL == "" || (!strings.HasPrefix(longURL, "http://") && !strings.HasPrefix(longURL, "https://")) {
		return nil, status.Error(codes.InvalidArgument, "long_url must be a http(s) URL")
	}

	code := ""
	created := false
	// 随机短码存在极小概率撞库，靠唯一索引 + 重试保证正确。
	for i := 0; i < 5; i++ {
		candidate := genCode(7)
		link := &model.Link{ShortCode: candidate, LongURL: longURL, CreatorID: req.GetUserId()}
		err := s.db.WithContext(ctx).Create(link).Error
		if err == nil {
			code, created = candidate, true
			break
		}
		if strings.Contains(strings.ToLower(err.Error()), "duplicate entry") {
			continue
		}
		return nil, status.Error(codes.Internal, "create link failed")
	}
	if !created {
		return nil, status.Error(codes.Internal, "generate short code failed")
	}

	// 新短码同时进入布隆过滤器与热点缓存；缓存写失败不影响主流程。
	s.filter.Add(code)
	_ = s.rdb.Set(ctx, "link:"+code, longURL, s.cfg.Cache.TTL.D()).Err()

	return &pb.CreateShortLinkResponse{
		ShortCode: code,
		ShortUrl:  strings.TrimSuffix(s.cfg.BaseURL, "/") + "/" + code,
		LongUrl:   longURL,
	}, nil
}

// incrClickAsync 点击计数与跳转主链路解耦，不因为统计写库拖慢 302。
func (s *LinkService) incrClickAsync(code string) {
	go func() {
		_ = s.db.Model(&model.Link{}).
			Where("short_code = ?", code).
			UpdateColumn("click_count", gorm.Expr("click_count + 1")).Error
	}()
}

// ResolveShortCode 三级读取：布隆过滤器 → Redis → MySQL。
func (s *LinkService) ResolveShortCode(ctx context.Context, req *pb.ResolveShortCodeRequest) (*pb.ResolveShortCodeResponse, error) {
	code := req.GetShortCode()
	if code == "" {
		return nil, status.Error(codes.InvalidArgument, "short_code is required")
	}

	// 第一级：布隆过滤器判定不存在时一定不存在，直接拦截，挡住缓存穿透。
	if !s.filter.MightContain(code) {
		return &pb.ResolveShortCodeResponse{Found: false, Source: "bloom_miss"}, nil
	}

	cacheKey := "link:" + code
	// 第二级：Redis 缓存热点映射，命中即返回，无需访问数据库。
	if val, err := s.rdb.Get(ctx, cacheKey).Result(); err == nil {
		s.incrClickAsync(code)
		return &pb.ResolveShortCodeResponse{LongUrl: val, Found: true, Source: "redis"}, nil
	}

	// 第三级：回源 MySQL。
	var link model.Link
	if err := s.db.WithContext(ctx).Where("short_code = ?", code).First(&link).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &pb.ResolveShortCodeResponse{Found: false, Source: "mysql_miss"}, nil
		}
		return nil, status.Error(codes.Internal, "query link failed")
	}

	// 回填缓存，让后续相同短码走 Redis 快路径。
	_ = s.rdb.Set(ctx, cacheKey, link.LongURL, s.cfg.Cache.TTL.D()).Err()
	s.incrClickAsync(code)
	return &pb.ResolveShortCodeResponse{LongUrl: link.LongURL, Found: true, Source: "mysql"}, nil
}
