#!/usr/bin/env python3
"""Move trusted admin identity validation behind authenticated assignment."""

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise RuntimeError(f"{label}: expected 1 occurrence, found {count}")
    return text.replace(old, new)


admin_path = ROOT / "backend/internal/usecases/admin/admin_auth_service.go"
admin = admin_path.read_text(encoding="utf-8")
admin = replace_once(
    admin,
    'AdminID         uuid.UUID `json:"admin_id" validate:"required"`',
    'AdminID         uuid.UUID `json:"-"`',
    "change-password trusted AdminID",
)
admin = replace_once(
    admin,
    '''type UpdateAdminRequest struct {
\tAdminID     uuid.UUID                  `json:"admin_id" validate:"required"`
\tFirstName   *string                    `json:"first_name,omitempty"`
\tLastName    *string                    `json:"last_name,omitempty"`
\tEmail       *string                    `json:"email,omitempty"`
\tRole        *entities.AdminRole        `json:"role,omitempty"`
\tPermissions []entities.AdminPermission `json:"permissions,omitempty"`
\tIsActive    *bool                      `json:"is_active,omitempty"`
}''',
    '''type UpdateAdminRequest struct {
\tAdminID     uuid.UUID                  `json:"-"`
\tFirstName   *string                    `json:"first_name,omitempty" validate:"omitempty,min=1,max=100"`
\tLastName    *string                    `json:"last_name,omitempty" validate:"omitempty,min=1,max=100"`
\tEmail       *string                    `json:"email,omitempty" validate:"omitempty,email,max=254"`
\tRole        *entities.AdminRole        `json:"role,omitempty" validate:"omitempty,oneof=super_admin admin event_manager support analyst"`
\tPermissions []entities.AdminPermission `json:"permissions,omitempty" validate:"max=64,dive,required"`
\tIsActive    *bool                      `json:"is_active,omitempty"`
}''',
    "update-admin trusted identity and limits",
)
admin = replace_once(
    admin,
    'AdminID uuid.UUID `json:"admin_id" validate:"required"`',
    'AdminID uuid.UUID `json:"-"`',
    "TOTP enroll trusted AdminID",
)
admin = replace_once(
    admin,
    '''type TOTPVerifyEnrollRequest struct {
\tAdminID  uuid.UUID `json:"admin_id" validate:"required"`
\tTOTPCode string    `json:"totp_code" validate:"required,len=6"`
}''',
    '''type TOTPVerifyEnrollRequest struct {
\tAdminID  uuid.UUID `json:"-"`
\tTOTPCode string    `json:"totp_code" validate:"required,len=6,numeric"`
}''',
    "TOTP verify trusted AdminID and code",
)
admin = replace_once(
    admin,
    '''func (s *AdminAuthService) ChangePassword(ctx context.Context, req *ChangePasswordRequest) error {
\t// Get admin''',
    '''func (s *AdminAuthService) ChangePassword(ctx context.Context, req *ChangePasswordRequest) error {
\tif req == nil || req.AdminID == uuid.Nil {
\t\treturn entities.NewValidationError("admin_id", "authenticated admin is required")
\t}
\t// Get admin''',
    "change-password service identity validation",
)
admin = replace_once(
    admin,
    '''func (s *AdminAuthService) UpdateAdmin(ctx context.Context, req *UpdateAdminRequest) (*UpdateAdminResponse, error) {
\t// Get existing admin''',
    '''func (s *AdminAuthService) UpdateAdmin(ctx context.Context, req *UpdateAdminRequest) (*UpdateAdminResponse, error) {
\tif req == nil || req.AdminID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("admin_id", "target admin is required")
\t}
\t// Get existing admin''',
    "update-admin service identity validation",
)
admin = replace_once(
    admin,
    '''func (s *AdminAuthService) EnrollTOTP(ctx context.Context, req *TOTPEnrollRequest) (*TOTPEnrollResponse, error) {
\tadmin, err := s.adminRepo.GetByID(ctx, req.AdminID)''',
    '''func (s *AdminAuthService) EnrollTOTP(ctx context.Context, req *TOTPEnrollRequest) (*TOTPEnrollResponse, error) {
\tif req == nil || req.AdminID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("admin_id", "authenticated admin is required")
\t}
\tadmin, err := s.adminRepo.GetByID(ctx, req.AdminID)''',
    "TOTP enroll service identity validation",
)
admin = replace_once(
    admin,
    '''func (s *AdminAuthService) VerifyTOTPEnrollment(ctx context.Context, req *TOTPVerifyEnrollRequest) error {
\tadmin, err := s.adminRepo.GetByID(ctx, req.AdminID)''',
    '''func (s *AdminAuthService) VerifyTOTPEnrollment(ctx context.Context, req *TOTPVerifyEnrollRequest) error {
\tif req == nil || req.AdminID == uuid.Nil {
\t\treturn entities.NewValidationError("admin_id", "authenticated admin is required")
\t}
\tadmin, err := s.adminRepo.GetByID(ctx, req.AdminID)''',
    "TOTP verify service identity validation",
)
admin_path.write_text(admin, encoding="utf-8")

server_path = ROOT / "backend/internal/interfaces/http/server/server.go"
server = server_path.read_text(encoding="utf-8")
server = replace_once(
    server,
    '''\tvar body struct {
\t\tCurrentPassword string `json:"current_password" binding:"required"`
\t\tNewPassword     string `json:"new_password" binding:"required"`
\t\tConfirmPassword string `json:"confirm_password"`
\t}''',
    '''\tvar body struct {
\t\tCurrentPassword string `json:"current_password" binding:"required,max=128"`
\t\tNewPassword     string `json:"new_password" binding:"required,min=8,max=128"`
\t\tConfirmPassword string `json:"confirm_password" binding:"omitempty,min=8,max=128,eqfield=NewPassword"`
\t}''',
    "server admin password limits",
)
server = replace_once(
    server,
    '''\tvar body struct {
\t\tTOTPCode string `json:"totp_code"`
\t\tCode     string `json:"code"`
\t}''',
    '''\tvar body struct {
\t\tTOTPCode string `json:"totp_code" binding:"omitempty,len=6,numeric"`
\t\tCode     string `json:"code" binding:"omitempty,len=6,numeric"`
\t}''',
    "TOTP alias code limits",
)
server = replace_once(
    server,
    '''\tif body.TOTPCode == "" {
\t\tbody.TOTPCode = body.Code
\t}
\tif body.TOTPCode == "" {''',
    '''\tif body.TOTPCode != "" && body.Code != "" && body.TOTPCode != body.Code {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "conflicting TOTP code aliases"})
\t\treturn
\t}
\tif body.TOTPCode == "" {
\t\tbody.TOTPCode = body.Code
\t}
\tif body.TOTPCode == "" {''',
    "TOTP alias conflict validation",
)
server = replace_once(
    server,
    '''\tvar body struct {
\t\tPassword string `json:"password"`
\t\tTOTPCode string `json:"totp_code"`
\t}''',
    '''\tvar body struct {
\t\tPassword string `json:"password" binding:"required,max=128"`
\t\tTOTPCode string `json:"totp_code" binding:"required,len=6,numeric"`
\t}''',
    "TOTP disable limits",
)
server_path.write_text(server, encoding="utf-8")

test_path = ROOT / "backend/internal/interfaces/http/handlers/mutation_validation_test.go"
test = test_path.read_text(encoding="utf-8")
if '"github.com/uduxpass/backend/internal/usecases/admin"' not in test:
    test = replace_once(
        test,
        '"github.com/google/uuid"',
        '"github.com/google/uuid"\n\t"github.com/uduxpass/backend/internal/usecases/admin"',
        "admin validation test import",
    )
if "func TestAdminTrustedIDsAreNotClientBound" in test:
    raise SystemExit("admin trusted-ID regression test already exists")
test += r'''

func TestAdminTrustedIDsAreNotClientBound(t *testing.T) {
	var password admin.ChangePasswordRequest
	if err := bindStrictJSON(testJSONContext(`{"current_password":"CurrentPass!1","new_password":"NewPass!234"}`), &password); err != nil {
		t.Fatalf("admin password body rejected before trusted AdminID assignment: %v", err)
	}
	if password.AdminID != uuid.Nil {
		t.Fatalf("client populated server-owned password AdminID: %s", password.AdminID)
	}
	if err := bindStrictJSON(testJSONContext(`{"admin_id":"11111111-1111-4111-8111-111111111111","current_password":"CurrentPass!1","new_password":"NewPass!234"}`), &password); err == nil {
		t.Fatal("expected spoofed admin_id field to be rejected")
	}

	var update admin.UpdateAdminRequest
	if err := bindStrictJSON(testJSONContext(`{"first_name":"Updated"}`), &update); err != nil {
		t.Fatalf("admin update body rejected before trusted path AdminID assignment: %v", err)
	}
	if update.AdminID != uuid.Nil {
		t.Fatalf("client populated server-owned update AdminID: %s", update.AdminID)
	}
}
'''
test_path.write_text(test, encoding="utf-8")

print("trusted admin context validation correction applied")
