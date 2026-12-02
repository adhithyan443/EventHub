/**
 * Extracts organizer event payment summaries from the backend response envelope
 * `{ success: true, data: { summaries: [...] } }`.
 */
export function extractOrganizerEventPaymentSummaries(response) {
  if (!response) return [];
  if (Array.isArray(response?.data?.summaries)) {
    return response.data.summaries;
  }
  if (Array.isArray(response?.data?.events)) {
    return response.data.events;
  }
  if (Array.isArray(response?.summaries)) {
    return response.summaries;
  }
  if (Array.isArray(response)) {
    return response;
  }
  return [];
}

/**
 * Finds the exact payment summary for the requested event ID.
 * Never falls back to summaries[0]. Returns null if not present.
 */
export function findEventPaymentSummaryById(response, eventId) {
  if (!eventId) return null;
  const summaries = extractOrganizerEventPaymentSummaries(response);
  return (
    summaries.find((item) => item && String(item.event_id) === String(eventId)) ||
    null
  );
}

/**
 * Resolves the UI display state for event financial metrics so API failures
 * produce an explicit unavailable state instead of fabricated ₹0.00 values.
 */
export function resolvePaymentSummaryDisplayState({
  isPreview = false,
  loading = false,
  error = null,
  paymentSummary = null,
} = {}) {
  if (isPreview) {
    return { status: "preview", summary: null, error: null };
  }
  if (loading) {
    return { status: "loading", summary: null, error: null };
  }
  if (error) {
    return { status: "error", summary: null, error: String(error) };
  }
  if (!paymentSummary) {
    return {
      status: "empty",
      summary: {
        tickets_sold: 0,
        gross_captured_amount: 0,
        total_refunded_amount: 0,
        net_captured_amount: 0,
        exceptional_captured_amount: 0,
        exceptional_refunded_amount: 0,
        platform_fees: 0,
        organizer_earnings: 0,
        successfully_completed_payments_count: 0,
        pending_payments_count: 0,
        failed_payments_count: 0,
        payments_with_successful_refunds_count: 0,
      },
      error: null,
    };
  }
  return { status: "ready", summary: paymentSummary, error: null };
}

export function createEmptyAdminOverallSummary() {
  return {
    total_events: 0,
    gross_captured_amount: "0.00",
    total_refunded_amount: "0.00",
    net_captured_amount: "0.00",
    exceptional_captured_amount: "0.00",
    exceptional_refunded_amount: "0.00",
    currency: "INR",
    refund_required_count: 0,
    unallocated_captured_count: 0,
  };
}

/**
 * Normalizes admin overall payment summary fields from `/admin/payments/summary-by-event`.
 */
export function normalizeAdminOverallPaymentSummary(overallSummary) {
  if (!overallSummary || typeof overallSummary !== "object") {
    return null;
  }
  return {
    total_events: Number(overallSummary.total_events ?? 0),
    gross_captured_amount: overallSummary.gross_captured_amount ?? "0.00",
    total_refunded_amount: overallSummary.total_refunded_amount ?? "0.00",
    net_captured_amount: overallSummary.net_captured_amount ?? "0.00",
    exceptional_captured_amount:
      overallSummary.exceptional_captured_amount ?? "0.00",
    exceptional_refunded_amount:
      overallSummary.exceptional_refunded_amount ?? "0.00",
    currency: overallSummary.currency || "INR",
    refund_required_count: Number(overallSummary.refund_required_count ?? 0),
    unallocated_captured_count: Number(
      overallSummary.unallocated_captured_count ?? 0
    ),
  };
}

/**
 * Distinguishes loading/error/missing states from genuine zero overall summaries
 * on AdminPaymentsPage so API errors never render fabricated ₹0.00 KPI cards.
 */
export function resolveAdminOverallSummaryState({
  loading = false,
  error = "",
  overallSummary = null,
} = {}) {
  if (loading && !overallSummary) {
    return { status: "loading", summary: null, error: null };
  }
  if (error) {
    return { status: "error", summary: null, error: String(error) };
  }
  if (!overallSummary) {
    return { status: "unavailable", summary: null, error: "Summary unavailable" };
  }
  return { status: "ready", summary: overallSummary, error: null };
}
