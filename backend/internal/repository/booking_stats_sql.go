package repository

// Shared authoritative booking, ticket, and payment SQL predicates for event and organizer statistics.
// All expressions expect booking rows aliased as `b` (and `p` for payment-scoped queries).
//
// Payment lifecycle rules:
// - Eligible organizer revenue comes ONLY from the single primary SUCCESS payment per booking (paid_at IS NOT NULL).
// - Exceptional captures (status = 'REFUND_REQUIRED', paid_at IS NOT NULL) arise from duplicate captures or
//   expired-reservation / cancelled-booking captures routed to customer refund escrow (account 2020).
// - Refunds against REFUND_REQUIRED payments must NEVER reduce eligible organizer revenue or net captured totals;
//   exceptional captures and their refunds are tracked separately for reconciliation.

const authoritativeSuccessfulPaymentExistsSQL = `EXISTS (
	SELECT 1
	FROM payments p_paid
	WHERE p_paid.booking_id = b.id
	  AND p_paid.status = 'SUCCESS'
	  AND p_paid.paid_at IS NOT NULL
)`

const primaryCapturedPaymentIDSQL = `
	SELECT p_primary.id
	FROM payments p_primary
	WHERE p_primary.booking_id = b.id
	  AND p_primary.status = 'SUCCESS'
	  AND p_primary.paid_at IS NOT NULL
	ORDER BY p_primary.paid_at DESC NULLS LAST, p_primary.created_at DESC, p_primary.id DESC
	LIMIT 1
`

// primaryCapturedPaymentCondition identifies the single primary eligible SUCCESS payment
// for booking alias `b` across payment-joined queries (`payments AS p`).
const primaryCapturedPaymentCondition = `(p.status = 'SUCCESS' AND p.paid_at IS NOT NULL AND p.id = (` + primaryCapturedPaymentIDSQL + `))`

// primarySuccessfulPaymentCondition additionally restricts to CONFIRMED or PARTIALLY_CANCELLED bookings.
const primarySuccessfulPaymentCondition = `(p.status = 'SUCCESS' AND p.paid_at IS NOT NULL AND b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED') AND p.id = (` + primaryCapturedPaymentIDSQL + `))`

const paymentScopedSuccessfulRefundedExprSQL = `(
	SELECT COALESCE(SUM(r.amount), 0)
	FROM refunds r
	WHERE r.payment_id = p.id
	  AND r.status = 'SUCCESS'
)`

const refundRequiredPendingConditionSQL = `p.status = 'REFUND_REQUIRED' AND p.amount > COALESCE((
	SELECT SUM(r.amount)
	FROM refunds r
	WHERE r.payment_id = p.id
	  AND r.status = 'SUCCESS'
	  AND r.gateway_refund_id IS NOT NULL
	  AND r.processed_at IS NOT NULL
), 0)`

const paymentSuccessfulRefundExistsSQL = `EXISTS (
	SELECT 1
	FROM refunds r
	WHERE r.payment_id = p.id
	  AND r.status = 'SUCCESS'
	  AND r.gateway_refund_id IS NOT NULL
	  AND r.processed_at IS NOT NULL
)`

const primaryCapturedPaymentAmountExprSQL = `COALESCE((
	SELECT p.amount
	FROM payments p
	WHERE p.booking_id = b.id
	  AND p.status = 'SUCCESS'
	  AND p.paid_at IS NOT NULL
	ORDER BY p.paid_at DESC NULLS LAST, p.created_at DESC, p.id DESC
	LIMIT 1
), 0)`

// eligibleBookingRefundedAmountExprSQL sums successful refunds attributed specifically
// to the booking's primary eligible SUCCESS payment, excluding refunds on REFUND_REQUIRED captures.
const eligibleBookingRefundedAmountExprSQL = `COALESCE((
	SELECT SUM(r.amount)
	FROM refunds r
	WHERE r.booking_id = b.id
	  AND r.payment_id = (` + primaryCapturedPaymentIDSQL + `)
	  AND r.status = 'SUCCESS'
), 0)`

const exceptionalCapturedPaymentAmountExprSQL = `COALESCE((
	SELECT SUM(p.amount)
	FROM payments p
	WHERE p.booking_id = b.id
	  AND p.status = 'REFUND_REQUIRED'
	  AND p.paid_at IS NOT NULL
), 0)`

const exceptionalBookingRefundedAmountExprSQL = `COALESCE((
	SELECT SUM(r.amount)
	FROM refunds r
	INNER JOIN payments p ON p.id = r.payment_id
	WHERE r.booking_id = b.id
	  AND p.status = 'REFUND_REQUIRED'
	  AND p.paid_at IS NOT NULL
	  AND r.status = 'SUCCESS'
), 0)`

// authoritativeActiveTicketsForBookingExprSQL calculates confirmed active tickets for booking alias `b`.
// Rules:
// 1. Only CONFIRMED or PARTIALLY_CANCELLED bookings with an authoritative successful payment qualify.
// 2. When ticket rows exist for the booking, only VALID or USED tickets are counted (incomplete ticket records never inflate via booking_items).
// 3. PARTIALLY_CANCELLED or refunded bookings never fall back to SUM(booking_items.quantity).
// 4. Only CONFIRMED paid bookings with zero ticket records and zero successful refunds fall back to SUM(booking_items.quantity).
const authoritativeActiveTicketsForBookingExprSQL = `CASE
	WHEN b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')
	 AND ` + authoritativeSuccessfulPaymentExistsSQL + `
	THEN
		CASE
			WHEN EXISTS (SELECT 1 FROM tickets t WHERE t.booking_id = b.id)
				THEN (SELECT COUNT(t.id) FROM tickets t WHERE t.booking_id = b.id AND t.status IN ('VALID', 'USED'))
			WHEN b.status = 'PARTIALLY_CANCELLED'
			  OR EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS')
				THEN 0
			ELSE (SELECT COALESCE(SUM(bi.quantity), 0) FROM booking_items bi WHERE bi.booking_id = b.id)
		END
	ELSE 0
END`
