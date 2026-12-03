package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrRefundNotFound        = errors.New("refund not found")
	ErrRefundAlreadyProcessed = errors.New("refund has already been processed")
	ErrGatewayRefundFailed   = errors.New("payment gateway failed to process refund")
	ErrRefundInProgress      = errors.New("refund is already in progress")
	ErrRefundExceedsPayment  = errors.New("total refund amount exceeds captured payment amount")
	ErrInvalidRefundAmount   = errors.New("refund amount must be greater than zero")
)

type RefundStatus = string

const (
	RefundStatusPending    RefundStatus = "PENDING"
	RefundStatusProcessing RefundStatus = "PROCESSING"
	RefundStatusSuccess    RefundStatus = "SUCCESS"
	RefundStatusFailed     RefundStatus = "FAILED"
)

type Refund struct {
	ID              uuid.UUID       `json:"id"`
	BookingID       uuid.UUID       `json:"booking_id"`
	PaymentID       uuid.UUID       `json:"payment_id"`
	GatewayRefundID *string         `json:"gateway_refund_id,omitempty"`
	Amount          decimal.Decimal `json:"amount"`
	Status          string          `json:"status"`
	Reason          string          `json:"reason"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	ProcessedAt     *time.Time      `json:"processed_at,omitempty"`
}

type RefundResult struct {
	RefundID string
	Amount   decimal.Decimal
	Status   string
	Receipt  string
}

type PaymentRefundProvider interface {
	Refund(
		ctx context.Context,
		gatewayPaymentID string,
		amount decimal.Decimal,
		currency string,
		idempotencyKey string,
	) (*RefundResult, error)
	FetchRefunds(
		ctx context.Context,
		gatewayPaymentID string,
	) ([]RefundResult, error)
}

type RefundRepository interface {
	Create(ctx context.Context, refund *Refund) error
	FindByID(ctx context.Context, id uuid.UUID) (*Refund, error)
	FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*Refund, error)
	FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]Refund, error)
	FindByEventID(ctx context.Context, eventID uuid.UUID) ([]Refund, error)
	FindByPaymentID(ctx context.Context, paymentID uuid.UUID) ([]Refund, error)
	FindByGatewayRefundID(ctx context.Context, gatewayRefundID string) (*Refund, error)
	FindByGatewayRefundIDForUpdate(ctx context.Context, gatewayRefundID string) (*Refund, error)
	FindStuckRefunds(ctx context.Context, olderThan time.Time, limit int) ([]Refund, error)
	Update(ctx context.Context, refund *Refund) error
}
