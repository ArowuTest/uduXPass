#!/usr/bin/env python3
"""Apply final authentication, order, payment and account mutation validation."""

from __future__ import annotations

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(path: str) -> str:
    return (ROOT / path).read_text(encoding="utf-8")


def write(path: str, text: str) -> None:
    (ROOT / path).write_text(text, encoding="utf-8")


def replace(text: str, old: str, new: str, count: int, label: str) -> str:
    actual = text.count(old)
    if actual == count:
        return text.replace(old, new)
    if label == "profile normalization" and count == 1 and actual == 3:
        section_start = text.index("func (s *Server) handleUpdateProfile")
        section_end = text.index("// profileChangeError", section_start)
        section = text[section_start:section_end]
        section_count = section.count(old)
        if section_count != 1:
            raise RuntimeError(f"{label}: expected 1 occurrence in handleUpdateProfile, found {section_count}")
        return text[:section_start] + section.replace(old, new) + text[section_end:]
    raise RuntimeError(f"{label}: expected {count}, found {actual}")


def update_auth_service() -> None:
    path = "backend/internal/usecases/auth/auth_service.go"
    text = read(path)
    old = '''type RegisterRequest struct {
\tEmail          string `json:"email" validate:"required,email"`
\tPassword       string `json:"password" validate:"required,min=8"`
\tFirstName      string `json:"firstName" validate:"required"`     // Accept camelCase from frontend
\tLastName       string `json:"lastName" validate:"required"`      // Accept camelCase from frontend
\tFirstNameSnake string `json:"first_name" validate:"omitempty"`   // Backwards-compatible alias
\tLastNameSnake  string `json:"last_name" validate:"omitempty"`    // Backwards-compatible alias
\tPhoneNumber    string `json:"phone_number" validate:"omitempty"` // Optional
\tPhone          string `json:"phone" validate:"omitempty"`        // Optional - Alias for phone_number
}
'''
    new = '''type RegisterRequest struct {
\tEmail          string `json:"email" validate:"required,email,max=254"`
\tPassword       string `json:"password" validate:"required,min=8,max=128"`
\tFirstName      string `json:"firstName" validate:"required,min=1,max=100"`   // Accept camelCase from frontend
\tLastName       string `json:"lastName" validate:"required,min=1,max=100"`    // Accept camelCase from frontend
\tFirstNameSnake string `json:"first_name" validate:"omitempty,min=1,max=100"` // Backwards-compatible alias
\tLastNameSnake  string `json:"last_name" validate:"omitempty,min=1,max=100"`  // Backwards-compatible alias
\tPhoneNumber    string `json:"phone_number" validate:"omitempty,max=32"`      // Optional
\tPhone          string `json:"phone" validate:"omitempty,max=32"`             // Optional - Alias for phone_number
}
'''
    text = replace(text, old, new, 1, "registration DTO limits")
    old_normalize = '''// NormalizeAliases accepts both current camelCase and legacy snake_case clients.
func (r *RegisterRequest) NormalizeAliases() {
\tif r.FirstName == "" {
\t\tr.FirstName = r.FirstNameSnake
\t}
\tif r.LastName == "" {
\t\tr.LastName = r.LastNameSnake
\t}
}
'''
    new_normalize = '''// ValidateAliases rejects ambiguous requests that provide conflicting canonical
// and compatibility fields.
func (r *RegisterRequest) ValidateAliases() error {
\tif r.FirstName != "" && r.FirstNameSnake != "" && strings.TrimSpace(r.FirstName) != strings.TrimSpace(r.FirstNameSnake) {
\t\treturn entities.NewValidationError("first_name", "conflicting first-name aliases")
\t}
\tif r.LastName != "" && r.LastNameSnake != "" && strings.TrimSpace(r.LastName) != strings.TrimSpace(r.LastNameSnake) {
\t\treturn entities.NewValidationError("last_name", "conflicting last-name aliases")
\t}
\tif r.Phone != "" && r.PhoneNumber != "" && strings.TrimSpace(r.Phone) != strings.TrimSpace(r.PhoneNumber) {
\t\treturn entities.NewValidationError("phone", "conflicting phone aliases")
\t}
\treturn nil
}

// NormalizeAliases accepts both current camelCase and legacy snake_case clients.
func (r *RegisterRequest) NormalizeAliases() {
\tif r.FirstName == "" {
\t\tr.FirstName = r.FirstNameSnake
\t}
\tif r.LastName == "" {
\t\tr.LastName = r.LastNameSnake
\t}
\tr.Email = strings.ToLower(strings.TrimSpace(r.Email))
\tr.FirstName = strings.TrimSpace(r.FirstName)
\tr.LastName = strings.TrimSpace(r.LastName)
\tr.Phone = strings.TrimSpace(r.Phone)
\tr.PhoneNumber = strings.TrimSpace(r.PhoneNumber)
}
'''
    text = replace(text, old_normalize, new_normalize, 1, "registration alias validation")
    text = replace(
        text,
        'Email    string `json:"email" validate:"required,email"`\n\tPassword string `json:"password" validate:"required"`',
        'Email    string `json:"email" validate:"required,email,max=254"`\n\tPassword string `json:"password" validate:"required,max=128"`',
        1,
        "buyer login limits",
    )
    write(path, text)


def update_auth_handler() -> None:
    path = "backend/internal/interfaces/http/handlers/auth_handler.go"
    text = read(path)
    text = replace(
        text,
        '''\treq.NormalizeAliases()

\t// Validate request''',
        '''\tif err := req.ValidateAliases(); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed", "details": err.Error()})
\t\treturn
\t}
\treq.NormalizeAliases()

\t// Validate request''',
        1,
        "registration alias call",
    )
    text = replace(
        text,
        '''\t// Validate request
\tif err := validateStruct(&req); err != nil {''',
        '''\treq.Email = strings.ToLower(strings.TrimSpace(req.Email))

\t// Validate request
\tif err := validateStruct(&req); err != nil {''',
        1,
        "registration email normalization",
    )
    text = replace(text, 'Phone string `json:"phone" validate:"required"`', 'Phone string `json:"phone" validate:"required,max=32"`', 2, "phone auth limits")
    text = replace(
        text,
        '''\tif err := validateStruct(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "a valid phone number is required"})
\t\treturn
\t}

\tif err := h.authService.InitiatePhoneAuth(c.Request.Context(), req.Phone); err != nil {''',
        '''\tif err := validateStruct(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "a valid phone number is required"})
\t\treturn
\t}
\treq.Phone = strings.TrimSpace(req.Phone)

\tif err := h.authService.InitiatePhoneAuth(c.Request.Context(), req.Phone); err != nil {''',
        1,
        "phone normalization",
    )
    old_phone_verify = '''\tvar req struct {
\t\tPhone string `json:"phone" validate:"required,max=32"`
\t\tOTP   string `json:"otp"`
\t\tCode  string `json:"code"`
\t}
'''
    new_phone_verify = '''\tvar req struct {
\t\tPhone string `json:"phone" validate:"required,max=32"`
\t\tOTP   string `json:"otp" validate:"omitempty,min=4,max=12,numeric"`
\t\tCode  string `json:"code" validate:"omitempty,min=4,max=12,numeric"`
\t}
'''
    text = replace(text, old_phone_verify, new_phone_verify, 1, "phone verify DTO")
    text = replace(
        text,
        '''\tcode := req.OTP
\tif code == "" {
\t\tcode = req.Code
\t}

\tresponse, err :=''',
        '''\treq.Phone = strings.TrimSpace(req.Phone)
\tif req.OTP != "" && req.Code != "" && req.OTP != req.Code {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "conflicting otp aliases"})
\t\treturn
\t}
\tcode := req.OTP
\tif code == "" {
\t\tcode = req.Code
\t}
\tif code == "" {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "verification code is required"})
\t\treturn
\t}

\tresponse, err :=''',
        1,
        "phone verify aliases",
    )
    old_google = '''\tvar req struct {
\t\tCredential string `json:"credential"`
\t\tIDToken    string `json:"id_token"`
\t}
'''
    new_google = '''\tvar req struct {
\t\tCredential string `json:"credential" validate:"omitempty,min=16,max=16384"`
\t\tIDToken    string `json:"id_token" validate:"omitempty,min=16,max=16384"`
\t}
'''
    text = replace(text, old_google, new_google, 1, "Google token DTO")
    text = replace(
        text,
        '''\ttoken := req.Credential
\tif token == "" {
\t\ttoken = req.IDToken
\t}

\tresponse, err :=''',
        '''\tif req.Credential != "" && req.IDToken != "" && req.Credential != req.IDToken {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "conflicting Google token aliases"})
\t\treturn
\t}
\ttoken := req.Credential
\tif token == "" {
\t\ttoken = req.IDToken
\t}
\tif token == "" {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "Google credential is required"})
\t\treturn
\t}

\tresponse, err :=''',
        1,
        "Google token aliases",
    )
    text = replace(text, 'RefreshToken string `json:"refresh_token"`', 'RefreshToken string `json:"refresh_token" validate:"omitempty,min=32,max=8192"`', 1, "buyer refresh limit")
    write(path, text)


def update_admin_auth_service() -> None:
    path = "backend/internal/usecases/admin/admin_auth_service.go"
    text = read(path)
    text = replace(text, '"fmt"\n', '"fmt"\n\t"strings"\n', 1, "admin strings import")
    old = '''type AdminLoginRequest struct {
\tEmail     string `json:"email"`
\tUsername  string `json:"username"` // Alias for email
\tPassword  string `json:"password" validate:"required"`
\tTOTPCode  string `json:"totp_code"` // Required when two_factor_enabled = true
\tIPAddress string `json:"ip_address,omitempty"`
\tUserAgent string `json:"user_agent,omitempty"`
}
'''
    new = '''type AdminLoginRequest struct {
\tEmail     string `json:"email" validate:"omitempty,email,max=254"`
\tUsername  string `json:"username" validate:"omitempty,max=254"` // Alias for email
\tPassword  string `json:"password" validate:"required,max=128"`
\tTOTPCode  string `json:"totp_code" validate:"omitempty,len=6,numeric"` // Required when two_factor_enabled = true
\tIPAddress string `json:"-"`
\tUserAgent string `json:"-"`
}
'''
    text = replace(text, old, new, 1, "admin login DTO")
    old_get = '''func (r *AdminLoginRequest) GetEmail() string {
\tif r.Email != "" {
\t\treturn r.Email
\t}
\treturn r.Username
}
'''
    new_get = '''func (r *AdminLoginRequest) GetEmail() string {
\tif r.Email != "" && r.Username != "" && !strings.EqualFold(strings.TrimSpace(r.Email), strings.TrimSpace(r.Username)) {
\t\treturn ""
\t}
\tif r.Email != "" {
\t\treturn strings.ToLower(strings.TrimSpace(r.Email))
\t}
\treturn strings.ToLower(strings.TrimSpace(r.Username))
}
'''
    text = replace(text, old_get, new_get, 1, "admin identity aliases")
    old_create = '''type CreateAdminRequest struct {
\tEmail       string                     `json:"email" validate:"required,email"`
\tPassword    string                     `json:"password" validate:"required,min=8"`
\tFirstName   string                     `json:"first_name" validate:"required"`
\tLastName    string                     `json:"last_name" validate:"required"`
\tRole        entities.AdminRole         `json:"role" validate:"required"`
\tPermissions []entities.AdminPermission `json:"permissions,omitempty"`
}
'''
    new_create = '''type CreateAdminRequest struct {
\tEmail       string                     `json:"email" validate:"required,email,max=254"`
\tPassword    string                     `json:"password" validate:"required,min=8,max=128"`
\tFirstName   string                     `json:"first_name" validate:"required,min=1,max=100"`
\tLastName    string                     `json:"last_name" validate:"required,min=1,max=100"`
\tRole        entities.AdminRole         `json:"role" validate:"required"`
\tPermissions []entities.AdminPermission `json:"permissions,omitempty" validate:"max=64,dive,required"`
}
'''
    text = replace(text, old_create, new_create, 1, "admin creation DTO")
    text = replace(
        text,
        'CurrentPassword string    `json:"current_password" validate:"required"`\n\tNewPassword     string    `json:"new_password" validate:"required,min=8"`',
        'CurrentPassword string    `json:"current_password" validate:"required,max=128"`\n\tNewPassword     string    `json:"new_password" validate:"required,min=8,max=128"`',
        1,
        "admin password limits",
    )
    text = replace(text, 'RefreshToken string `json:"refresh_token" validate:"required"`', 'RefreshToken string `json:"refresh_token" validate:"required,min=32,max=8192"`', 1, "admin refresh limit")
    text = replace(
        text,
        '''func (s *AdminAuthService) CreateAdmin(ctx context.Context, req *CreateAdminRequest) (*CreateAdminResponse, error) {
\tif !isCreatableAdminRole(req.Role) {''',
        '''func (s *AdminAuthService) CreateAdmin(ctx context.Context, req *CreateAdminRequest) (*CreateAdminResponse, error) {
\treq.Email = strings.ToLower(strings.TrimSpace(req.Email))
\treq.FirstName = strings.TrimSpace(req.FirstName)
\treq.LastName = strings.TrimSpace(req.LastName)
\tif req.FirstName == "" || req.LastName == "" {
\t\treturn nil, entities.NewValidationError("name", "first and last name are required")
\t}
\tif !isCreatableAdminRole(req.Role) {''',
        1,
        "admin creation normalization",
    )
    write(path, text)


def update_order_service() -> None:
    path = "backend/internal/usecases/orders/order_service.go"
    text = read(path)
    old = '''type CreateOrderRequest struct {
\tUserID       uuid.UUID             `json:"user_id" validate:"required"`
\tEventID      uuid.UUID             `json:"event_id"`    // Optional: derived from first ticket tier if not provided
\tOrderLines   []CreateOrderLineItem `json:"order_lines"` // Standard field name
\tItems        []CreateOrderLineItem `json:"items"`       // Alias for order_lines (frontend compatibility)
\tCustomerInfo *CustomerInfo         `json:"customer_info,omitempty"`
}
'''
    new = '''type CreateOrderRequest struct {
\tUserID       uuid.UUID             `json:"-" validate:"required"`
\tEventID      uuid.UUID             `json:"event_id,omitempty"`                            // Optional: derived from first ticket tier if not provided
\tOrderLines   []CreateOrderLineItem `json:"order_lines,omitempty" validate:"max=100,dive"` // Standard field name
\tItems        []CreateOrderLineItem `json:"items,omitempty" validate:"max=100,dive"`       // Alias for order_lines (frontend compatibility)
\tCustomerInfo *CustomerInfo         `json:"customer_info,omitempty" validate:"omitempty"`
}
'''
    text = replace(text, old, new, 1, "order request DTO")
    old_validate = '''func (r *CreateOrderRequest) Validate() error {
\tif len(r.GetOrderLines()) == 0 {
\t\treturn fmt.Errorf("at least one order line item is required")
\t}
\treturn nil
}
'''
    new_validate = '''func (r *CreateOrderRequest) Validate() error {
\tif len(r.OrderLines) > 0 && len(r.Items) > 0 {
\t\treturn fmt.Errorf("provide either order_lines or items, not both")
\t}
\tlines := r.GetOrderLines()
\tif len(lines) == 0 {
\t\treturn fmt.Errorf("at least one order line item is required")
\t}
\tif len(lines) > 100 {
\t\treturn fmt.Errorf("no more than 100 order line items are allowed")
\t}
\treturn nil
}
'''
    text = replace(text, old_validate, new_validate, 1, "order alias and cardinality validation")
    text = replace(text, 'Quantity     int       `json:"quantity" validate:"required,min=1"`', 'Quantity     int       `json:"quantity" validate:"required,min=1,max=1000"`', 1, "order quantity max")
    old_customer = '''type CustomerInfo struct {
\tFirstName string `json:"first_name"`
\tLastName  string `json:"last_name"`
\tEmail     string `json:"email"`
\tPhone     string `json:"phone"`
}
'''
    new_customer = '''type CustomerInfo struct {
\tFirstName string `json:"first_name" validate:"omitempty,max=100"`
\tLastName  string `json:"last_name" validate:"omitempty,max=100"`
\tEmail     string `json:"email" validate:"omitempty,email,max=254"`
\tPhone     string `json:"phone" validate:"omitempty,max=32"`
}
'''
    text = replace(text, old_customer, new_customer, 1, "order customer limits")
    text = replace(
        text,
        'Status    *entities.OrderStatus `json:"status,omitempty"`\n\tPaymentID *uuid.UUID            `json:"payment_id,omitempty"`\n\tNotes     *string               `json:"notes,omitempty"`',
        'Status    *entities.OrderStatus `json:"status,omitempty" validate:"omitempty,oneof=pending payment_pending paid confirmed cancelled expired refunded partially_refunded"`\n\tPaymentID *uuid.UUID            `json:"payment_id,omitempty"`\n\tNotes     *string               `json:"notes,omitempty" validate:"omitempty,max=2000"`',
        1,
        "order update limits",
    )
    write(path, text)


def update_payment_service() -> None:
    path = "backend/internal/usecases/payments/payment_service.go"
    text = read(path)
    old = '''type InitiatePaymentRequest struct {
\tOrderID       uuid.UUID              `json:"order_id" validate:"required"`
\tUserID        uuid.UUID              `json:"user_id"` // required for email verification gate
\tPaymentMethod entities.PaymentMethod `json:"payment_method" validate:"required"`
\tCustomerInfo  PaymentCustomerInfo    `json:"customer_info" validate:"required"`
\tCallbackURL   string                 `json:"callback_url,omitempty"`
}
'''
    new = '''type InitiatePaymentRequest struct {
\tOrderID       uuid.UUID              `json:"order_id" validate:"required"`
\tUserID        uuid.UUID              `json:"-"` // set from authenticated context
\tPaymentMethod entities.PaymentMethod `json:"payment_method" validate:"required,oneof=paystack momo"`
\tCustomerInfo  PaymentCustomerInfo    `json:"customer_info" validate:"required"`
\tCallbackURL   string                 `json:"callback_url,omitempty" validate:"omitempty,max=2048"`
}
'''
    text = replace(text, old, new, 1, "payment initiation DTO")
    write(path, text)


def update_comp_service() -> None:
    path = "backend/internal/usecases/comps/comp_service.go"
    text = read(path)
    marker = '''func (s *CompService) AllocateFreeTickets(ctx context.Context, req *AllocateRequest) (*AllocateResponse, error) {
\tif s.signer == nil {'''
    replacement = '''func (s *CompService) AllocateFreeTickets(ctx context.Context, req *AllocateRequest) (*AllocateResponse, error) {
\tif req == nil || req.EventID == uuid.Nil || req.TicketTierID == uuid.Nil || req.AdminID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("allocation", "event, tier and issuing admin are required")
\t}
\tif len(req.PhoneNumbers) == 0 || len(req.PhoneNumbers) > 5000 {
\t\treturn nil, entities.NewValidationError("phone_numbers", "provide between 1 and 5000 recipients")
\t}
\tif len(req.Note) > 500 {
\t\treturn nil, entities.NewValidationError("note", "note exceeds 500 characters")
\t}
\tfor _, raw := range req.PhoneNumbers {
\t\tif len(strings.TrimSpace(raw)) > 64 {
\t\t\treturn nil, entities.NewValidationError("phone_numbers", "recipient number exceeds 64 characters")
\t\t}
\t}
\tif s.signer == nil {'''
    text = replace(text, marker, replacement, 1, "complimentary batch validation")
    write(path, text)


def update_common_helpers() -> None:
    path = "backend/internal/interfaces/http/handlers/common.go"
    text = read(path)
    marker = '''func ValidateOptionalHTTPURL(value *string) error {
\tif value == nil || strings.TrimSpace(*value) == "" {
\t\treturn nil
\t}
\traw := strings.TrimSpace(*value)
\tif len(raw) > 2048 {
\t\treturn fmt.Errorf("URL exceeds 2048 characters")
\t}
\tparsed, err := url.ParseRequestURI(raw)
\tif err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
\t\treturn fmt.Errorf("URL must be an absolute HTTP or HTTPS URL without credentials")
\t}
\t*value = raw
\treturn nil
}
'''
    helpers = marker + r'''

// ValidateTrustedHTTPURL requires an absolute HTTP(S) URL on the same origin as
// the configured application base. It prevents payment callback open redirects.
func ValidateTrustedHTTPURL(value, trustedBase string) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(trustedBase) == "" {
		return fmt.Errorf("URL and trusted base are required")
	}
	candidate, err := url.ParseRequestURI(strings.TrimSpace(value))
	if err != nil || candidate.Host == "" || candidate.User != nil || (candidate.Scheme != "http" && candidate.Scheme != "https") {
		return fmt.Errorf("URL must be an absolute HTTP or HTTPS URL without credentials")
	}
	trusted, err := url.ParseRequestURI(strings.TrimSpace(trustedBase))
	if err != nil || trusted.Host == "" || trusted.User != nil || (trusted.Scheme != "http" && trusted.Scheme != "https") {
		return fmt.Errorf("trusted base URL is invalid")
	}
	if !strings.EqualFold(candidate.Scheme, trusted.Scheme) || !strings.EqualFold(candidate.Host, trusted.Host) {
		return fmt.Errorf("URL must use the trusted application origin")
	}
	return nil
}

// ValidatePaymentCustomerFields bounds browser-supplied identity fields. Empty
// fields are allowed because the authenticated order is the authoritative source.
func ValidatePaymentCustomerFields(email, phone, firstName, lastName string) error {
	if len(email) > 254 || len(phone) > 32 || len(firstName) > 100 || len(lastName) > 100 {
		return fmt.Errorf("customer information exceeds allowed length")
	}
	if email != "" && validate.Var(email, "email,max=254") != nil {
		return fmt.Errorf("customer email is invalid")
	}
	return nil
}

// ValidateProviderReference bounds an opaque payment-provider reference and
// permits only the conservative characters used by supported providers.
func ValidateProviderReference(value string) error {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 128 {
		return fmt.Errorf("payment reference must contain between 1 and 128 characters")
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return fmt.Errorf("payment reference contains unsupported characters")
	}
	return nil
}
'''
    text = replace(text, marker, helpers, 1, "trusted payment helpers")
    write(path, text)


def update_server() -> None:
    path = "backend/internal/interfaces/http/server/server.go"
    text = read(path)
    text = replace(
        text,
        'FirstName string `json:"first_name"`\n\t\tLastName  string `json:"last_name"`',
        'FirstName string `json:"first_name" binding:"omitempty,min=1,max=100"`\n\t\tLastName  string `json:"last_name" binding:"omitempty,min=1,max=100"`',
        1,
        "profile name limits",
    )
    text = replace(
        text,
        '''\tctx := c.Request.Context()
\tuser, err := s.dbManager.Users().GetByID(ctx, userID)''',
        '''\treq.FirstName = strings.TrimSpace(req.FirstName)
\treq.LastName = strings.TrimSpace(req.LastName)
\tif req.FirstName == "" && req.LastName == "" {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "at least one profile field is required"})
\t\treturn
\t}

\tctx := c.Request.Context()
\tuser, err := s.dbManager.Users().GetByID(ctx, userID)''',
        1,
        "profile normalization",
    )
    text = replace(text, 'Email string `json:"email"`', 'Email string `json:"email" binding:"required,email,max=254"`', 2, "email change limits")
    text = replace(text, 'OTP   string `json:"otp"`', 'OTP   string `json:"otp" binding:"required,min=4,max=12,numeric"`', 2, "profile OTP limits")
    text = replace(text, 'Phone string `json:"phone"`', 'Phone string `json:"phone" binding:"required,max=32"`', 2, "phone change limits")
    text = replace(
        text,
        'CurrentPassword string `json:"current_password" binding:"required"`\n\t\tNewPassword     string `json:"new_password"     binding:"required"`\n\t\tConfirmPassword string `json:"confirm_password" binding:"required"`',
        'CurrentPassword string `json:"current_password" binding:"required,max=128"`\n\t\tNewPassword     string `json:"new_password" binding:"required,min=8,max=128"`\n\t\tConfirmPassword string `json:"confirm_password" binding:"required,min=8,max=128,eqfield=NewPassword"`',
        1,
        "buyer password limits",
    )
    for function in ("handleQueueJoin", "handleQueueStatus"):
        old = f'''func (s *Server) {function}(c *gin.Context) {{
\tuid, ok := s.getUserID(c)
\tif !ok {{
\t\treturn
\t}}
'''
        new = old + '''\teventID, eventIDErr := uuid.Parse(c.Param("eventId"))
\tif eventIDErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid event ID"})
\t\treturn
\t}
'''
        text = replace(text, old, new, 1, f"{function} UUID validation")
    text = replace(text, 'c.Param("eventId"), uid.String()', 'eventID.String(), uid.String()', 2, "queue canonical event ID")
    old_callback = '''\t// Set callback URL to frontend order confirmation page if not provided
\tif req.CallbackURL == "" {
\t\tfrontendURL := getEnv("FRONTEND_URL", "http://localhost:3000")
\t\treq.CallbackURL = frontendURL + "/orders/" + req.OrderID.String()
\t}
'''
    new_callback = '''\t// Set or validate the callback URL against the configured frontend origin.
\tfrontendURL := strings.TrimRight(getEnv("FRONTEND_URL", "http://localhost:3000"), "/")
\tif req.CallbackURL == "" {
\t\treq.CallbackURL = frontendURL + "/orders/" + req.OrderID.String()
\t} else if err := handlers.ValidateTrustedHTTPURL(req.CallbackURL, frontendURL); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "callback_url must use the configured frontend origin"})
\t\treturn
\t}
'''
    text = replace(text, old_callback, new_callback, 1, "trusted payment callback")
    text = replace(
        text,
        '''\tresp, err := s.paymentService.InitiatePayment(c.Request.Context(), &req)''',
        '''\tif err := handlers.ValidatePaymentCustomerFields(req.CustomerInfo.Email, req.CustomerInfo.Phone, req.CustomerInfo.FirstName, req.CustomerInfo.LastName); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid customer information"})
\t\treturn
\t}
\tresp, err := s.paymentService.InitiatePayment(c.Request.Context(), &req)''',
        1,
        "payment customer validation",
    )
    text = replace(
        text,
        '''\tpaymentID, parseErr := uuid.Parse(paymentIDStr)
\tif parseErr != nil {
\t\t// Not a UUID — treat as a provider reference (e.g. Paystack trxref)''',
        '''\tpaymentID, parseErr := uuid.Parse(paymentIDStr)
\tif parseErr != nil {
\t\tif err := handlers.ValidateProviderReference(paymentIDStr); err != nil {
\t\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment reference"})
\t\t\treturn
\t\t}
\t\t// Not a UUID — treat as a provider reference (e.g. Paystack trxref)''',
        1,
        "payment reference validation",
    )
    text = replace(
        text,
        'EventID string `json:"event_id" binding:"required"`\n\t\tPhone   string `json:"phone" binding:"required"`',
        'EventID string `json:"event_id" binding:"required,uuid"`\n\t\tPhone   string `json:"phone" binding:"required,max=32"`',
        1,
        "MoMo eligibility limits",
    )
    write(path, text)


def write_tests() -> None:
    target = ROOT / "backend/internal/interfaces/http/handlers/mutation_validation_test.go"
    target.write_text(r'''package handlers

import "testing"

func TestValidateTrustedHTTPURL(t *testing.T) {
	if err := ValidateTrustedHTTPURL("https://app.example.com/orders/123", "https://app.example.com"); err != nil {
		t.Fatalf("trusted callback rejected: %v", err)
	}
	for _, candidate := range []string{
		"https://evil.example/orders/123",
		"javascript:alert(1)",
		"https://user:pass@app.example.com/orders/123",
	} {
		if err := ValidateTrustedHTTPURL(candidate, "https://app.example.com"); err == nil {
			t.Fatalf("expected callback rejection for %q", candidate)
		}
	}
}

func TestValidatePaymentCustomerFields(t *testing.T) {
	if err := ValidatePaymentCustomerFields("buyer@example.com", "+2348012345678", "Buyer", "Example"); err != nil {
		t.Fatalf("valid customer rejected: %v", err)
	}
	if err := ValidatePaymentCustomerFields("not-an-email", "", "", ""); err == nil {
		t.Fatal("expected malformed email rejection")
	}
}

func TestValidateProviderReference(t *testing.T) {
	if err := ValidateProviderReference("paystack_ref-123.abc"); err != nil {
		t.Fatalf("valid reference rejected: %v", err)
	}
	for _, value := range []string{"", "../../etc/passwd", "ref with spaces"} {
		if err := ValidateProviderReference(value); err == nil {
			t.Fatalf("expected provider reference rejection for %q", value)
		}
	}
}
''', encoding="utf-8")


def main() -> None:
    update_auth_service()
    update_auth_handler()
    update_admin_auth_service()
    update_order_service()
    update_payment_service()
    update_comp_service()
    update_common_helpers()
    update_server()
    write_tests()
    print("endpoint validation batch 3b applied")


if __name__ == "__main__":
    main()
