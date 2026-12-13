package token_test

import (
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/token"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestJWTService_GenerateAndValidateAccessToken(t *testing.T) {
	const testSecret = "test-jwt-secret-key-for-unit-tests"
	svc := token.NewJWTService(testSecret)
	otherSvc := token.NewJWTService("different-secret-key")
	userID := uuid.New()

	validToken, err := svc.GenerateAccessToken(userID, "CUSTOMER")
	if err != nil {
		t.Fatalf("GenerateAccessToken() unexpected error: %v", err)
	}
	if validToken == "" {
		t.Fatal("GenerateAccessToken() returned empty token")
	}

	expiredClaims := jwt.MapClaims{
		"userId": userID.String(),
		"role":   "CUSTOMER",
		"iat":    time.Now().Add(-30 * time.Minute).Unix(),
		"exp":    time.Now().Add(-15 * time.Minute).Unix(),
	}
	expiredToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("failed to sign expired token: %v", err)
	}

	wrongAlgToken, err := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{
		"userId": userID.String(),
		"role":   "CUSTOMER",
		"exp":    time.Now().Add(15 * time.Minute).Unix(),
	}).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("failed to sign HS512 token: %v", err)
	}

	wrongSecretToken, err := otherSvc.GenerateAccessToken(userID, "CUSTOMER")
	if err != nil {
		t.Fatalf("otherSvc.GenerateAccessToken() unexpected error: %v", err)
	}

	tests := []struct {
		name     string
		tokenStr string
		wantErr  bool
		wantRole string
	}{
		{
			name:     "valid access token",
			tokenStr: validToken,
			wantErr:  false,
			wantRole: "CUSTOMER",
		},
		{
			name:     "empty token string",
			tokenStr: "",
			wantErr:  true,
		},
		{
			name:     "malformed token string",
			tokenStr: "not.a.valid.jwt",
			wantErr:  true,
		},
		{
			name:     "signed with wrong secret",
			tokenStr: wrongSecretToken,
			wantErr:  true,
		},
		{
			name:     "unexpected signing method HS512",
			tokenStr: wrongAlgToken,
			wantErr:  true,
		},
		{
			name:     "expired token",
			tokenStr: expiredToken,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := svc.ValidateAccessToken(tc.tokenStr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (claims: %+v)", claims)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if claims["userId"] != userID.String() {
				t.Errorf("expected userId %q, got %v", userID.String(), claims["userId"])
			}
			if claims["role"] != tc.wantRole {
				t.Errorf("expected role %q, got %v", tc.wantRole, claims["role"])
			}
			if _, ok := claims["exp"]; !ok {
				t.Error("expected exp claim to be present")
			}
			if _, ok := claims["iat"]; !ok {
				t.Error("expected iat claim to be present")
			}
		})
	}
}
