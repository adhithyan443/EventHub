package ticket

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNewQRService(t *testing.T) {
	tests := []struct {
		name    string
		secret  string
		wantErr error
	}{
		{
			name:    "valid secret",
			secret:  "this-is-a-valid-secret-with-32-chars",
			wantErr: nil,
		},
		{
			name:    "Secret with exactly 32 character",
			secret:  "12345678901234567890123456789012",
			wantErr: nil,
		},
		{
			name:    "Secret shorter than 32 character",
			secret:  "short-secret",
			wantErr: ErrInvalidQRSecret,
		},
		{
			name:    "Empty secret",
			secret:  "",
			wantErr: ErrInvalidQRSecret,
		},
		{
			name:    "Whitespaces only secret",
			secret:  "",
			wantErr: ErrInvalidQRSecret,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, err := NewQRService(tt.secret)

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("expected error %v, got %v", tt.wantErr, err)
			}

			if tt.wantErr == nil && service == nil {
				t.Error("expected QRService, got nil")
			}

			if tt.wantErr != nil && service != nil {
				t.Error("expected nil QRService for invalid secret")
			}
		})
	}
}

func TestGeneratePayload(t *testing.T) {
	secret := "this-is-a-valid-secret-with-32-chars"

	service, err := NewQRService(secret)

	if err != nil {
		t.Fatalf("failed to create QR service: %v", err)
	}

	t.Run("Valid ticket UUID", func(t *testing.T) {
		ticketID := uuid.New()

		payload, err := service.GeneratePayload(ticketID)

		if err != nil {
			t.Fatalf("expected payload, got empty string")
		}

		id, signature, ok := strings.Cut(payload, ".")

		if !ok {
			t.Fatal("expected payload to contain a separator")
		}

		if id != ticketID.String() {
			t.Errorf("expected ticket ID %s, got %s", ticketID, id)
		}

		if signature == "" {
			t.Error("expected signature, got empty string")
		}
	})

	t.Run("Nil ticket UUID", func(t *testing.T) {
		payload, err := service.GeneratePayload(uuid.Nil)

		if !errors.Is(err, ErrInvalidQRPayload) {
			t.Errorf("expected ErrInvalidQRPayload, got %v", err)
		}

		if payload != "" {
			t.Errorf("expected empty payload, got %s", payload)
		}
	})
}

func TestVerifyPayload(t *testing.T) {
	secret := "this-is-a-valid-secret-with-32-chars"

	service, err := NewQRService(secret)
	if err != nil {
		t.Fatalf("failed to create QR service: %v", err)
	}

	ticketID := uuid.New()

	// Generate a valid payload to use in our tests.
	validPayload, err := service.GeneratePayload(ticketID)
	if err != nil {
		t.Fatalf("failed to generate payload: %v", err)
	}

	t.Run("Valid payload", func(t *testing.T) {
		gotID, err := service.VerifyPayload(validPayload)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if gotID != ticketID {
			t.Errorf("expected ticket ID %s, got %s", ticketID, gotID)
		}
	})

	tests := []struct {
		name    string
		payload string
	}{
		{
			name:    "Empty payload",
			payload: "",
		},
		{
			name:    "Missing separator",
			payload: ticketID.String(),
		},
		{
			name:    "Empty ticket ID",
			payload: ".signature",
		},
		{
			name:    "Empty signature",
			payload: ticketID.String() + ".",
		},
		{
			name:    "Invalid UUID",
			payload: "invalid-uuid.signature",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotID, err := service.VerifyPayload(tt.payload)

			if !errors.Is(err, ErrInvalidQRPayload) {
				t.Errorf("expected ErrInvalidQRPayload, got %v", err)
			}

			if gotID != uuid.Nil {
				t.Errorf("expected uuid.Nil, got %s", gotID)
			}
		})
	}

	t.Run("Tampered ticket ID", func(t *testing.T) {
		_, signature, _ := strings.Cut(validPayload, ".")

		tamperedID := uuid.New()
		payload := tamperedID.String() + "." + signature

		_, err := service.VerifyPayload(payload)

		if !errors.Is(err, ErrInvalidQRPayload) {
			t.Errorf("expected ErrInvalidQRPayload, got %v", err)
		}
	})

	t.Run("Tampered signature", func(t *testing.T) {
		id, signature, _ := strings.Cut(validPayload, ".")

		// Change the first character of the signature.
		replacement := "0"
		if signature[0] == '0' {
			replacement = "1"
		}

		tamperedSignature := replacement + signature[1:]
		payload := id + "." + tamperedSignature

		_, err := service.VerifyPayload(payload)

		if !errors.Is(err, ErrInvalidQRPayload) {
			t.Errorf("expected ErrInvalidQRPayload, got %v", err)
		}
	})
}
