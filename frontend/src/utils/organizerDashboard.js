/**
 * Helpers for normalizing Organizer Dashboard API payloads and profile display names.
 */

const asObject = (value) =>
  value && typeof value === "object" && !Array.isArray(value) ? value : null;

const pickFirstNonEmptyText = (...candidates) => {
  for (const candidate of candidates) {
    if (typeof candidate === "string") {
      const trimmed = candidate.trim();
      if (trimmed.length > 0) {
        return trimmed;
      }
    }
  }
  return "";
};

/**
 * Unwraps the payment overview API envelope and normalizes backend overview keys.
 * Supports `{ success, data: {...} }` as well as pre-unwrapped overview objects.
 */
export function extractOrganizerOverview(response) {
  const outer = asObject(response);
  if (!outer) {
    return null;
  }

  const raw = asObject(outer.data) ?? outer;

  const successfulPaymentsCount = Number(
    raw.successfully_completed_payments_count ?? raw.successful_payments_count ?? 0
  );

  return {
    ...raw,
    organizer_earnings: Number(
      raw.organizer_earnings ?? raw.organizer_allocated_revenue ?? 0
    ),
    gross_captured_amount: Number(
      raw.gross_captured_amount ?? raw.total_ticket_sales_amount ?? 0
    ),
    total_platform_fees: Number(
      raw.total_platform_fees ?? raw.platform_fees ?? 0
    ),
    total_tickets_sold: Number(raw.total_tickets_sold ?? raw.tickets_sold ?? 0),
    successfully_completed_payments_count: successfulPaymentsCount,
    total_payments_count: Number(
      raw.total_payments_count ??
        raw.total_payment_transactions_count ??
        successfulPaymentsCount
    ),
    total_events: Number(raw.total_events ?? raw.active_events_count ?? 0),
  };
}

/**
 * Extracts the recent payments array from `{ data: [...] }`, `{ data: { payments } }`,
 * `{ payments }`, or a plain array response.
 */
export function extractRecentPayments(response) {
  if (Array.isArray(response)) {
    return response;
  }
  const outer = asObject(response);
  if (!outer) {
    return [];
  }
  if (Array.isArray(outer.data)) {
    return outer.data;
  }
  if (Array.isArray(outer.data?.payments)) {
    return outer.data.payments;
  }
  if (Array.isArray(outer.payments)) {
    return outer.payments;
  }
  return [];
}

/**
 * Normalizes a backend OrganizerPaymentListItem into display-safe table row fields.
 */
export function normalizeRecentOrderItem(item) {
  const row = asObject(item) ?? {};
  const id = pickFirstNonEmptyText(row.id, row.payment_id, row.booking_id);
  const bookingNumber = pickFirstNonEmptyText(
    row.booking_number,
    row.booking_reference,
    id
  );
  const eventTitle = pickFirstNonEmptyText(
    row.event?.title,
    row.event_title,
    row.event_name
  );
  const customerName = pickFirstNonEmptyText(
    row.customer?.name,
    row.customer?.full_name,
    row.customer_name,
    "Guest"
  );
  const customerEmail = pickFirstNonEmptyText(
    row.customer?.email,
    row.customer_email
  );
  const status = pickFirstNonEmptyText(row.status, row.payment_status, "UNKNOWN");

  return {
    id: id || bookingNumber || customerEmail || "unknown-order",
    bookingNumber: bookingNumber || "—",
    eventTitle: eventTitle || "—",
    customerName,
    customerEmail,
    amount: Number(row.amount ?? row.total_amount ?? 0),
    status,
    createdAt: row.created_at ?? row.paid_at ?? null,
  };
}

/**
 * Resolves the organizer's greeting name from profile and authenticated user state
 * without falling back to a hardcoded business placeholder.
 */
export function resolveOrganizerGreetingName({ profile, user } = {}) {
  const resolved = pickFirstNonEmptyText(
    profile?.business_name,
    profile?.organization_name,
    profile?.company_name,
    user?.full_name,
    user?.name,
    profile?.email,
    user?.email
  );
  return resolved || "Organizer";
}
