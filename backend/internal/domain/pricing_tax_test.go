package domain

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricingTaxConfiguration_ResolveStatus(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := base.Add(48 * time.Hour)
	cancelledAt := base.Add(24 * time.Hour)

	tests := []struct {
		name   string
		config PricingTaxConfiguration
		at     time.Time
		want   string
	}{
		{
			name:   "before EffectiveFrom is SCHEDULED",
			config: PricingTaxConfiguration{EffectiveFrom: base, EffectiveTo: &end},
			at:     base.Add(-1 * time.Second),
			want:   PricingTaxStatusScheduled,
		},
		{
			name:   "at EffectiveFrom is ACTIVE",
			config: PricingTaxConfiguration{EffectiveFrom: base, EffectiveTo: &end},
			at:     base,
			want:   PricingTaxStatusActive,
		},
		{
			name:   "at EffectiveTo is SUPERSEDED (half-open interval)",
			config: PricingTaxConfiguration{EffectiveFrom: base, EffectiveTo: &end},
			at:     end,
			want:   PricingTaxStatusSuperseded,
		},
		{
			name:   "open-ended EffectiveTo remains ACTIVE",
			config: PricingTaxConfiguration{EffectiveFrom: base, EffectiveTo: nil},
			at:     base.Add(1000 * time.Hour),
			want:   PricingTaxStatusActive,
		},
		{
			name:   "cancelled config before CancelledAt reflects pre-cancellation state",
			config: PricingTaxConfiguration{EffectiveFrom: base, CancelledAt: &cancelledAt, Status: PricingTaxStatusCancelled},
			at:     base.Add(12 * time.Hour),
			want:   PricingTaxStatusActive,
		},
		{
			name:   "cancelled config at CancelledAt is CANCELLED",
			config: PricingTaxConfiguration{EffectiveFrom: base, CancelledAt: &cancelledAt, Status: PricingTaxStatusCancelled},
			at:     cancelledAt,
			want:   PricingTaxStatusCancelled,
		},
		{
			name:   "static CANCELLED without CancelledAt is CANCELLED",
			config: PricingTaxConfiguration{EffectiveFrom: base, Status: PricingTaxStatusCancelled},
			at:     base,
			want:   PricingTaxStatusCancelled,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.config.ResolveStatus(tc.at))
		})
	}
}

func TestCalculatePricing(t *testing.T) {
	tests := []struct {
		name         string
		items        []SeatReservationItem
		config       *PricingTaxConfiguration
		want         PricingBreakdown
		wantErr      error
	}{
		{
			name:    "nil config returns ErrPricingConfigurationUnavailable",
			items:   []SeatReservationItem{{Quantity: 1, Price: decimal.NewFromInt(100)}},
			config:  nil,
			wantErr: ErrPricingConfigurationUnavailable,
		},
		{
			name:    "zero quantity item returns ErrInvalidReservationRequest",
			items:   []SeatReservationItem{{Quantity: 0, Price: decimal.NewFromInt(100)}},
			config:  &PricingTaxConfiguration{},
			wantErr: ErrInvalidReservationRequest,
		},
		{
			name:    "negative price item returns ErrInvalidReservationRequest",
			items:   []SeatReservationItem{{Quantity: 1, Price: decimal.NewFromInt(-1)}},
			config:  &PricingTaxConfiguration{},
			wantErr: ErrInvalidReservationRequest,
		},
		{
			name:  "free tickets only produce zero fee and zero tax",
			items: []SeatReservationItem{{Quantity: 3, Price: decimal.Zero}},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.NewFromInt(5),
				TaxEnabled:         true,
				TaxPercent:         decimal.NewFromInt(18),
				TaxBasis:           TaxBasisTotalBeforeTax,
				TaxRulesValidated:  true,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.Zero,
				PaidSubtotal:    decimal.Zero,
				PlatformFee:     decimal.Zero,
				TaxAmount:       decimal.Zero,
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.Zero,
				PaidTicketCount: 0,
				FreeTicketCount: 3,
			},
		},
		{
			name: "tax basis PLATFORM_FEE_ONLY computes fee on paid subtotal and tax on fee only",
			items: []SeatReservationItem{
				{Quantity: 2, Price: decimal.NewFromInt(500)}, // 1000
				{Quantity: 1, Price: decimal.Zero},           // free
			},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.NewFromInt(5),  // 5% of 1000 = 50.00
				TaxEnabled:         true,
				TaxPercent:         decimal.NewFromInt(18), // 18% of 50 = 9.00
				TaxBasis:           TaxBasisPlatformFeeOnly,
				TaxRulesValidated:  true,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.NewFromInt(1000),
				PaidSubtotal:    decimal.NewFromInt(1000),
				PlatformFee:     decimal.RequireFromString("50.00"),
				TaxAmount:       decimal.RequireFromString("9.00"),
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.RequireFromString("1059.00"),
				PaidTicketCount: 2,
				FreeTicketCount: 1,
			},
		},
		{
			name:  "tax basis SUBTOTAL_ONLY computes tax on paid subtotal",
			items: []SeatReservationItem{{Quantity: 1, Price: decimal.NewFromInt(1000)}},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.NewFromInt(5),  // 50.00
				TaxEnabled:         true,
				TaxPercent:         decimal.NewFromInt(18), // 18% of 1000 = 180.00
				TaxBasis:           TaxBasisSubtotalOnly,
				TaxRulesValidated:  true,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.NewFromInt(1000),
				PaidSubtotal:    decimal.NewFromInt(1000),
				PlatformFee:     decimal.RequireFromString("50.00"),
				TaxAmount:       decimal.RequireFromString("180.00"),
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.RequireFromString("1230.00"),
				PaidTicketCount: 1,
				FreeTicketCount: 0,
			},
		},
		{
			name:  "tax basis TOTAL_BEFORE_TAX computes tax on paid subtotal plus platform fee",
			items: []SeatReservationItem{{Quantity: 1, Price: decimal.NewFromInt(1000)}},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.NewFromInt(5),  // 50.00
				TaxEnabled:         true,
				TaxPercent:         decimal.NewFromInt(18), // 18% of 1050 = 189.00
				TaxBasis:           TaxBasisTotalBeforeTax,
				TaxRulesValidated:  true,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.NewFromInt(1000),
				PaidSubtotal:    decimal.NewFromInt(1000),
				PlatformFee:     decimal.RequireFromString("50.00"),
				TaxAmount:       decimal.RequireFromString("189.00"),
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.RequireFromString("1239.00"),
				PaidTicketCount: 1,
				FreeTicketCount: 0,
			},
		},
		{
			name:  "unvalidated tax rules yield zero tax even when TaxEnabled is true",
			items: []SeatReservationItem{{Quantity: 1, Price: decimal.NewFromInt(1000)}},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.NewFromInt(5),
				TaxEnabled:         true,
				TaxPercent:         decimal.NewFromInt(18),
				TaxBasis:           TaxBasisTotalBeforeTax,
				TaxRulesValidated:  false,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.NewFromInt(1000),
				PaidSubtotal:    decimal.NewFromInt(1000),
				PlatformFee:     decimal.RequireFromString("50.00"),
				TaxAmount:       decimal.Zero,
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.RequireFromString("1050.00"),
				PaidTicketCount: 1,
				FreeTicketCount: 0,
			},
		},
		{
			name:  "banker rounding (half-to-even) rounds 0.005 to even",
			items: []SeatReservationItem{{Quantity: 1, Price: decimal.RequireFromString("10.05")}},
			config: &PricingTaxConfiguration{
				PlatformFeeEnabled: true,
				PlatformFeePercent: decimal.RequireFromString("2.5"), // 10.05 * 0.025 = 0.25125 -> 0.25
				TaxEnabled:         true,
				TaxPercent:         decimal.RequireFromString("10"), // 0.25 * 0.10 = 0.025 -> 0.02 (half-to-even!)
				TaxBasis:           TaxBasisPlatformFeeOnly,
				TaxRulesValidated:  true,
			},
			want: PricingBreakdown{
				Subtotal:        decimal.RequireFromString("10.05"),
				PaidSubtotal:    decimal.RequireFromString("10.05"),
				PlatformFee:     decimal.RequireFromString("0.25"),
				TaxAmount:       decimal.RequireFromString("0.02"),
				DiscountAmount:  decimal.Zero,
				TotalAmount:     decimal.RequireFromString("10.32"),
				PaidTicketCount: 1,
				FreeTicketCount: 0,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CalculatePricing(tc.items, tc.config)
			if tc.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.True(t, got.Subtotal.Equal(tc.want.Subtotal), "Subtotal: want %s got %s", tc.want.Subtotal, got.Subtotal)
			assert.True(t, got.PaidSubtotal.Equal(tc.want.PaidSubtotal), "PaidSubtotal: want %s got %s", tc.want.PaidSubtotal, got.PaidSubtotal)
			assert.True(t, got.PlatformFee.Equal(tc.want.PlatformFee), "PlatformFee: want %s got %s", tc.want.PlatformFee, got.PlatformFee)
			assert.True(t, got.TaxAmount.Equal(tc.want.TaxAmount), "TaxAmount: want %s got %s", tc.want.TaxAmount, got.TaxAmount)
			assert.True(t, got.TotalAmount.Equal(tc.want.TotalAmount), "TotalAmount: want %s got %s", tc.want.TotalAmount, got.TotalAmount)
			assert.Equal(t, tc.want.PaidTicketCount, got.PaidTicketCount)
			assert.Equal(t, tc.want.FreeTicketCount, got.FreeTicketCount)
		})
	}
}
