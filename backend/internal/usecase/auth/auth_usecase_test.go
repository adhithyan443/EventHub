package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/google/uuid"
)

func assertAppErrorCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected AppError with code %q, got nil", wantCode)
	}
	var appErr *appErrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *appErrors.AppError, got %T (%v)", err, err)
	}
	if appErr.Code != wantCode {
		t.Errorf("expected AppError code %q, got %q (message: %s)", wantCode, appErr.Code, appErr.Message)
	}
}

func TestAuthUsecase_Login(t *testing.T) {
	const rawPassword = "Password@123"
	activeUserID := uuid.New()
	blockedUserID := uuid.New()
	inactiveUserID := uuid.New()

	tests := []struct {
		name         string
		input        LoginInput
		setup        func(env *authTestEnv)
		wantErr      bool
		wantErrCode  string
		wantSentinel error
		wantUserID   uuid.UUID
	}{
		{
			name: "valid login with uppercase and padded email",
			input: LoginInput{
				Email:    "  User@Example.COM ",
				Password: rawPassword,
			},
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:           activeUserID,
					FullName:     "Test User",
					Email:        "user@example.com",
					Phone:        "9876543210",
					PasswordHash: mustHashPassword(t, rawPassword),
					Role:         "CUSTOMER",
					Status:       "ACTIVE",
				})
			},
			wantErr:    false,
			wantUserID: activeUserID,
		},
		{
			name: "empty email returns validation error",
			input: LoginInput{
				Email:    "   ",
				Password: rawPassword,
			},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name: "empty password returns validation error",
			input: LoginInput{
				Email:    "user@example.com",
				Password: "",
			},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name: "user not found returns unauthorized",
			input: LoginInput{
				Email:    "missing@example.com",
				Password: rawPassword,
			},
			wantErr:     true,
			wantErrCode: "UNAUTHORIZED",
		},
		{
			name: "user repository error returns unauthorized",
			input: LoginInput{
				Email:    "user@example.com",
				Password: rawPassword,
			},
			setup: func(env *authTestEnv) {
				env.userRepo.findByEmailErr = errors.New("db connection lost")
			},
			wantErr:     true,
			wantErrCode: "UNAUTHORIZED",
		},
		{
			name: "invalid password returns unauthorized",
			input: LoginInput{
				Email:    "user@example.com",
				Password: "WrongPassword@1",
			},
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:           activeUserID,
					Email:        "user@example.com",
					PasswordHash: mustHashPassword(t, rawPassword),
					Role:         "CUSTOMER",
					Status:       "ACTIVE",
				})
			},
			wantErr:     true,
			wantErrCode: "UNAUTHORIZED",
		},
		{
			name: "blocked user account returns unauthorized",
			input: LoginInput{
				Email:    "blocked@example.com",
				Password: rawPassword,
			},
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:           blockedUserID,
					Email:        "blocked@example.com",
					PasswordHash: mustHashPassword(t, rawPassword),
					Role:         "CUSTOMER",
					Status:       "BLOCKED",
				})
			},
			wantErr:     true,
			wantErrCode: "UNAUTHORIZED",
		},
		{
			name: "inactive user account returns unauthorized",
			input: LoginInput{
				Email:    "inactive@example.com",
				Password: rawPassword,
			},
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:           inactiveUserID,
					Email:        "inactive@example.com",
					PasswordHash: mustHashPassword(t, rawPassword),
					Role:         "CUSTOMER",
					Status:       "INACTIVE",
				})
			},
			wantErr:     true,
			wantErrCode: "UNAUTHORIZED",
		},
		{
			name: "refresh token persistence failure propagates error",
			input: LoginInput{
				Email:    "user@example.com",
				Password: rawPassword,
			},
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:           activeUserID,
					Email:        "user@example.com",
					PasswordHash: mustHashPassword(t, rawPassword),
					Role:         "CUSTOMER",
					Status:       "ACTIVE",
				})
				env.refreshRepo.createErr = errors.New("refresh token insert failed")
			},
			wantErr:      true,
			wantSentinel: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newAuthTestEnv()
			if tc.setup != nil {
				tc.setup(env)
			}

			user, accessToken, refreshToken, err := env.usecase.Login(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrCode != "" {
					assertAppErrorCode(t, err, tc.wantErrCode)
				}
				if user != nil || accessToken != "" || refreshToken != "" {
					t.Errorf("expected empty auth result on error, got user=%v access=%q refresh=%q", user, accessToken, refreshToken)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if user == nil || user.ID != tc.wantUserID {
				t.Fatalf("expected user ID %s, got %+v", tc.wantUserID, user)
			}
			if accessToken == "" {
				t.Error("expected non-empty access token")
			}
			if refreshToken == "" {
				t.Error("expected non-empty refresh token")
			}

			claims, err := env.jwtSvc.ValidateAccessToken(accessToken)
			if err != nil {
				t.Fatalf("generated access token failed validation: %v", err)
			}
			if claims["userId"] != tc.wantUserID.String() {
				t.Errorf("expected JWT userId %q, got %v", tc.wantUserID.String(), claims["userId"])
			}

			stored, err := env.refreshRepo.FindByTokenHash(hashRefreshToken(refreshToken))
			if err != nil {
				t.Fatalf("expected refresh token to be persisted: %v", err)
			}
			if stored.UserID != tc.wantUserID {
				t.Errorf("expected stored refresh token UserID %s, got %s", tc.wantUserID, stored.UserID)
			}
		})
	}
}

func TestAuthUsecase_Register(t *testing.T) {
	validInput := RegisterInput{
		FullName: "  Adhithyan Raj ",
		Email:    " NewUser@Example.COM ",
		Password: "Password@123",
		Phone:    "9876543210",
	}

	tests := []struct {
		name        string
		input       RegisterInput
		setup       func(env *authTestEnv)
		wantErr     bool
		wantErrCode string
		check       func(t *testing.T, env *authTestEnv)
	}{
		{
			name:    "valid new registration creates pending registration and sends OTP",
			input:   validInput,
			wantErr: false,
			check: func(t *testing.T, env *authTestEnv) {
				reg, err := env.pendingRepo.FindByEmail("newuser@example.com")
				if err != nil {
					t.Fatalf("expected pending registration to be created: %v", err)
				}
				if reg.FullName != "Adhithyan Raj" {
					t.Errorf("expected trimmed FullName, got %q", reg.FullName)
				}
				if reg.OTPAttempts != 0 {
					t.Errorf("expected OTPAttempts=0, got %d", reg.OTPAttempts)
				}
				otp, ok := env.emailSvc.sentOTPs["newuser@example.com"]
				if !ok || len(otp) != 6 {
					t.Fatalf("expected 6-digit OTP email sent, got %q (sent=%v)", otp, ok)
				}
				if reg.OTPHash != hashOTP(otp) {
					t.Error("stored OTPHash does not match sent OTP")
				}
			},
		},
		{
			name:  "existing pending registration renews OTP and resets attempts",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.pendingRepo.seed(&domain.PendingRegistration{
					ID:           uuid.New(),
					FullName:     "Old Name",
					Email:        "newuser@example.com",
					Phone:        "9876543210",
					OTPHash:      hashOTP("000000"),
					OTPExpiresAt: time.Now().Add(-1 * time.Minute),
					OTPAttempts:  4,
				})
			},
			wantErr: false,
			check: func(t *testing.T, env *authTestEnv) {
				reg, err := env.pendingRepo.FindByEmail("newuser@example.com")
				if err != nil {
					t.Fatalf("expected pending registration to exist: %v", err)
				}
				if reg.OTPAttempts != 0 {
					t.Errorf("expected OTPAttempts reset to 0, got %d", reg.OTPAttempts)
				}
				if !reg.OTPExpiresAt.After(time.Now()) {
					t.Error("expected OTPExpiresAt to be renewed in the future")
				}
				if _, ok := env.emailSvc.sentOTPs["newuser@example.com"]; !ok {
					t.Error("expected renewed OTP email to be sent")
				}
			},
		},
		{
			name:        "empty full name fails validation",
			input:       RegisterInput{FullName: "  ", Email: "a@b.com", Password: "Password@123", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "invalid full name with digits fails validation",
			input:       RegisterInput{FullName: "John123", Email: "a@b.com", Password: "Password@123", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "empty email fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "", Password: "Password@123", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "invalid email format fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "not-an-email", Password: "Password@123", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "empty password fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "john@example.com", Password: "", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "weak password fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "john@example.com", Password: "weak", Phone: "9876543210"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "empty phone fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "john@example.com", Password: "Password@123", Phone: ""},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "invalid phone format fails validation",
			input:       RegisterInput{FullName: "John Doe", Email: "john@example.com", Password: "Password@123", Phone: "12345"},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:  "duplicate email returns conflict",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:    uuid.New(),
					Email: "newuser@example.com",
					Phone: "9999999999",
				})
			},
			wantErr:     true,
			wantErrCode: "CONFLICT",
		},
		{
			name:  "duplicate phone returns conflict",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.userRepo.seed(&domain.User{
					ID:    uuid.New(),
					Email: "other@example.com",
					Phone: "9876543210",
				})
			},
			wantErr:     true,
			wantErrCode: "CONFLICT",
		},
		{
			name:  "email reserved by active email change request returns conflict",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.emailChangeRepo.byNewEmail["newuser@example.com"] = &domain.EmailChangeRequest{
					ID:           uuid.New(),
					NewEmail:     "newuser@example.com",
					OTPExpiresAt: time.Now().Add(5 * time.Minute),
				}
			},
			wantErr:     true,
			wantErrCode: "CONFLICT",
		},
		{
			name:  "email service failure propagates error",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.emailSvc.sendOTPErr = errors.New("smtp unavailable")
			},
			wantErr: true,
		},
		{
			name:  "pending registration create failure propagates error",
			input: validInput,
			setup: func(env *authTestEnv) {
				env.pendingRepo.createErr = errors.New("db insert failed")
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newAuthTestEnv()
			if tc.setup != nil {
				tc.setup(env)
			}

			err := env.usecase.Register(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrCode != "" {
					assertAppErrorCode(t, err, tc.wantErrCode)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, env)
			}
		})
	}
}

func TestAuthUsecase_VerifyOTP(t *testing.T) {
	const validOTP = "123456"
	const testEmail = "verify@example.com"

	seedPending := func(env *authTestEnv, otp string, expiresAt time.Time, attempts int) uuid.UUID {
		id := uuid.New()
		env.pendingRepo.seed(&domain.PendingRegistration{
			ID:           id,
			FullName:     "Verified User",
			Email:        testEmail,
			Phone:        "9876543210",
			PasswordHash: "hashed-password",
			OTPHash:      hashOTP(otp),
			OTPExpiresAt: expiresAt,
			OTPAttempts:  attempts,
		})
		return id
	}

	tests := []struct {
		name        string
		input       VerifyOTPInput
		setup       func(env *authTestEnv)
		wantErr     bool
		wantErrCode string
		check       func(t *testing.T, env *authTestEnv, user *domain.User)
	}{
		{
			name: "valid OTP creates active customer user and deletes pending registration",
			input: VerifyOTPInput{
				Email: "  Verify@Example.COM ",
				OTP:   " 123456 ",
			},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), 0)
			},
			wantErr: false,
			check: func(t *testing.T, env *authTestEnv, user *domain.User) {
				if user == nil {
					t.Fatal("expected created user, got nil")
				}
				if user.Email != testEmail {
					t.Errorf("expected email %q, got %q", testEmail, user.Email)
				}
				if user.Role != "CUSTOMER" || user.Status != "ACTIVE" {
					t.Errorf("expected CUSTOMER/ACTIVE, got %s/%s", user.Role, user.Status)
				}
				if _, err := env.userRepo.FindByEmail(testEmail); err != nil {
					t.Errorf("expected user to be persisted in userRepo: %v", err)
				}
				if _, err := env.pendingRepo.FindByEmail(testEmail); !errors.Is(err, domain.ErrPendingRegistrationNotFound) {
					t.Errorf("expected pending registration to be deleted, got err=%v", err)
				}
			},
		},
		{
			name:        "missing email fails validation",
			input:       VerifyOTPInput{Email: " ", OTP: validOTP},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "missing OTP fails validation",
			input:       VerifyOTPInput{Email: testEmail, OTP: " "},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:        "pending registration not found fails validation",
			input:       VerifyOTPInput{Email: testEmail, OTP: validOTP},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
		},
		{
			name:  "invalid OTP increments attempts and returns validation error",
			input: VerifyOTPInput{Email: testEmail, OTP: "999999"},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), 1)
			},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
			check: func(t *testing.T, env *authTestEnv, _ *domain.User) {
				reg, err := env.pendingRepo.FindByEmail(testEmail)
				if err != nil {
					t.Fatalf("expected pending registration to remain: %v", err)
				}
				if reg.OTPAttempts != 2 {
					t.Errorf("expected OTPAttempts incremented to 2, got %d", reg.OTPAttempts)
				}
			},
		},
		{
			name:  "expired OTP fails validation without creating user",
			input: VerifyOTPInput{Email: testEmail, OTP: validOTP},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(-1*time.Minute), 0)
			},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
			check: func(t *testing.T, env *authTestEnv, _ *domain.User) {
				if _, err := env.userRepo.FindByEmail(testEmail); !errors.Is(err, domain.ErrUserNotFound) {
					t.Errorf("expected no user created on expired OTP, got err=%v", err)
				}
			},
		},
		{
			name:  "maximum OTP attempts reached rejects even valid OTP",
			input: VerifyOTPInput{Email: testEmail, OTP: validOTP},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), maxOTPAttempts)
			},
			wantErr:     true,
			wantErrCode: "VALIDATION_ERROR",
			check: func(t *testing.T, env *authTestEnv, _ *domain.User) {
				if _, err := env.userRepo.FindByEmail(testEmail); !errors.Is(err, domain.ErrUserNotFound) {
					t.Errorf("expected no user created when max attempts reached, got err=%v", err)
				}
			},
		},
		{
			name:  "email already exists inside transaction returns conflict",
			input: VerifyOTPInput{Email: testEmail, OTP: validOTP},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), 0)
				env.userRepo.seed(&domain.User{
					ID:    uuid.New(),
					Email: testEmail,
				})
			},
			wantErr:     true,
			wantErrCode: "CONFLICT",
		},
		{
			name:  "email reserved by active email change request returns conflict",
			input: VerifyOTPInput{Email: testEmail, OTP: validOTP},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), 0)
				env.emailChangeRepo.byNewEmail[testEmail] = &domain.EmailChangeRequest{
					ID:           uuid.New(),
					NewEmail:     testEmail,
					OTPExpiresAt: time.Now().Add(5 * time.Minute),
				}
			},
			wantErr:     true,
			wantErrCode: "CONFLICT",
		},
		{
			name:  "transaction failure propagates error",
			input: VerifyOTPInput{Email: testEmail, OTP: validOTP},
			setup: func(env *authTestEnv) {
				seedPending(env, validOTP, time.Now().Add(5*time.Minute), 0)
				env.txManager.txErr = errors.New("tx commit failed")
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newAuthTestEnv()
			if tc.setup != nil {
				tc.setup(env)
			}

			user, err := env.usecase.VerifyOTP(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrCode != "" {
					assertAppErrorCode(t, err, tc.wantErrCode)
				}
				if tc.check != nil {
					tc.check(t, env, user)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, env, user)
			}
		})
	}
}
