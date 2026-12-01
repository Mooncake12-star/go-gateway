// Package service 包含 user / link 两个 gRPC 服务的业务实现。
package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Mooncake12-star/go-gateway/internal/auth"
	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/model"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

type UserService struct {
	pb.UnimplementedUserServiceServer
	db  *gorm.DB
	cfg *config.Config
}

func NewUserService(db *gorm.DB, cfg *config.Config) *UserService {
	return &UserService{db: db, cfg: cfg}
}

func (s *UserService) Register(ctx context.Context, req *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	username := strings.TrimSpace(req.GetUsername())
	if username == "" || len(username) > 64 {
		return nil, status.Error(codes.InvalidArgument, "username must be 1-64 chars")
	}
	if len(req.GetPassword()) < 6 {
		return nil, status.Error(codes.InvalidArgument, "password must be at least 6 chars")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.GetPassword()), bcrypt.DefaultCost)
	if err != nil {
		return nil, status.Error(codes.Internal, "hash password failed")
	}
	user := &model.User{Username: username, PasswordHash: string(hash)}
	if err := s.db.WithContext(ctx).Create(user).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate entry") {
			return nil, status.Error(codes.AlreadyExists, "username already exists")
		}
		return nil, status.Error(codes.Internal, "create user failed")
	}
	return &pb.RegisterResponse{Id: user.ID, Username: user.Username}, nil
}

func (s *UserService) Login(ctx context.Context, req *pb.LoginRequest) (*pb.LoginResponse, error) {
	var user model.User
	if err := s.db.WithContext(ctx).Where("username = ?", req.GetUsername()).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Error(codes.Unauthenticated, "invalid username or password")
		}
		return nil, status.Error(codes.Internal, "query user failed")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.GetPassword())); err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid username or password")
	}
	token, expiresIn, err := auth.Sign(s.cfg.JWT.Secret, user.ID, user.Username, s.cfg.JWT.Expire.D())
	if err != nil {
		return nil, status.Error(codes.Internal, "sign token failed")
	}
	return &pb.LoginResponse{Token: token, UserId: user.ID, Username: user.Username, ExpiresIn: expiresIn}, nil
}

// ValidateToken 校验失败不视为 gRPC 错误，而是通过 valid=false 表达业务结果。
func (s *UserService) ValidateToken(_ context.Context, req *pb.ValidateTokenRequest) (*pb.ValidateTokenResponse, error) {
	claims, err := auth.Parse(s.cfg.JWT.Secret, req.GetToken())
	if err != nil {
		return &pb.ValidateTokenResponse{Valid: false}, nil
	}
	return &pb.ValidateTokenResponse{Valid: true, UserId: claims.UserID, Username: claims.Username}, nil
}
