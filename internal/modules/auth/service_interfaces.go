package auth

import (
	"context"

	"github.com/google/uuid"
)

type AuthService interface {
	GetAdminByID(ctx context.Context, id uuid.UUID) (*AdminDTO, error)
	Login(ctx context.Context, req LoginRequest) (*LoginResponse, error)
	RefreshToken(ctx context.Context, refreshToken string) (*LoginResponse, error)
	UpdateAvatar(ctx context.Context, adminID uuid.UUID, avatar string) error
}

type OTPService interface {
	RequestOTP(ctx context.Context, req RequestOTPRequest) (*RequestOTPResponse, error)
	VerifyOTP(ctx context.Context, req VerifyOTPRequest) (*LoginResponse, error)
	GetOTPList(ctx context.Context, query OTPListQuery, branchID *uuid.UUID) ([]OTPRequest, int64, error)
	CancelOTP(ctx context.Context, id uuid.UUID, actor *AdminActor) error
	GetDevices(ctx context.Context, nationalID string) ([]map[string]interface{}, error)
	RevokeDevice(ctx context.Context, nationalID, deviceUUID string) error
}

type RoleService interface {
	Create(ctx context.Context, actor *AdminActor, req CreateRoleRequest) (*Role, error)
	Update(ctx context.Context, actor *AdminActor, id uuid.UUID, req UpdateRoleRequest) (*Role, error)
	Delete(ctx context.Context, actor *AdminActor, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Role, error)
	FindAll(ctx context.Context) ([]RoleResponse, error)
}

type AdminService interface {
	Create(ctx context.Context, actor *AdminActor, req CreateAdminRequest) (*Admin, error)
	Update(ctx context.Context, actor *AdminActor, id uuid.UUID, req UpdateAdminRequest) (*Admin, error)
	Delete(ctx context.Context, actor *AdminActor, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Admin, error)
	FindAll(ctx context.Context, actor *AdminActor) ([]Admin, error)
	ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error
	PromoteEmployee(ctx context.Context, actor *AdminActor, req PromoteEmployeeRequest) (*Admin, error)
}

type BranchService interface {
	Create(ctx context.Context, req CreateBranchRequest) (*Branch, error)
	Update(ctx context.Context, id uuid.UUID, req UpdateBranchRequest) (*Branch, error)
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Branch, error)
	FindAll(ctx context.Context) ([]BranchResponse, error)
}
