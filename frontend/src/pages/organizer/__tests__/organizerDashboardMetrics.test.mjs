import assert from "node:assert/strict";
import test from "node:test";

import {
  extractOrganizerOverview,
  extractRecentPayments,
  normalizeRecentOrderItem,
  resolveOrganizerGreetingName,
} from "../../../utils/organizerDashboard.js";

test("extractOrganizerOverview unwraps { success, data } envelope and preserves real backend keys", () => {
  const apiResponse = {
    success: true,
    data: {
      gross_captured_amount: 45000,
      total_refunded_amount: 5000,
      net_captured_amount: 40000,
      total_tickets_sold: 36,
      total_ticket_sales_amount: 40000,
      total_platform_fees: 4000,
      organizer_earnings: 36000,
      total_events: 7,
      total_payments_count: 14,
      successfully_completed_payments_count: 12,
    },
  };

  const overview = extractOrganizerOverview(apiResponse);
  assert.ok(overview);
  assert.equal(overview.gross_captured_amount, 45000);
  assert.equal(overview.total_platform_fees, 4000);
  assert.equal(overview.organizer_earnings, 36000);
  assert.equal(overview.total_tickets_sold, 36);
  assert.equal(overview.successfully_completed_payments_count, 12);
  assert.equal(overview.total_payments_count, 14);
  assert.equal(overview.total_events, 7);
});

test("extractOrganizerOverview supports pre-unwrapped payloads and legacy fallback keys", () => {
  const overview = extractOrganizerOverview({
    organizer_allocated_revenue: 12500,
    total_ticket_sales_amount: 15000,
    platform_fees: 1500,
    tickets_sold: 10,
    successful_payments_count: 4,
    total_payment_transactions_count: 5,
    active_events_count: 3,
  });

  assert.equal(overview.organizer_earnings, 12500);
  assert.equal(overview.gross_captured_amount, 15000);
  assert.equal(overview.total_platform_fees, 1500);
  assert.equal(overview.total_tickets_sold, 10);
  assert.equal(overview.successfully_completed_payments_count, 4);
  assert.equal(overview.total_payments_count, 5);
  assert.equal(overview.total_events, 3);
  assert.equal(extractOrganizerOverview(null), null);
});

test("extractRecentPayments and normalizeRecentOrderItem map backend OrganizerPaymentListItem shape", () => {
  const rows = extractRecentPayments({
    success: true,
    data: [
      {
        id: "pay-123",
        booking_number: "BK-9042",
        event: { id: "evt-1", title: "Cloud Summit Kochi" },
        customer: { id: "usr-1", name: "Meera Nair", email: "meera@example.com" },
        ticket_quantity: 3,
        amount: 2997,
        status: "COMPLETED",
        created_at: "2026-12-01T10:15:00Z",
      },
    ],
  });

  assert.equal(rows.length, 1);
  const item = normalizeRecentOrderItem(rows[0]);
  assert.equal(item.id, "pay-123");
  assert.equal(item.bookingNumber, "BK-9042");
  assert.equal(item.eventTitle, "Cloud Summit Kochi");
  assert.equal(item.customerName, "Meera Nair");
  assert.equal(item.customerEmail, "meera@example.com");
  assert.equal(item.amount, 2997);
  assert.equal(item.status, "COMPLETED");
});

test("resolveOrganizerGreetingName avoids hardcoded placeholder and follows profile > user > email > Organizer", () => {
  assert.equal(
    resolveOrganizerGreetingName({
      profile: { business_name: "Kochi Tech Collective", email: "ops@ktc.in" },
      user: { full_name: "Arjun Menon", email: "arjun@ktc.in" },
    }),
    "Kochi Tech Collective"
  );

  assert.equal(
    resolveOrganizerGreetingName({
      profile: { business_name: "   " },
      user: { full_name: "Arjun Menon", email: "arjun@ktc.in" },
    }),
    "Arjun Menon"
  );

  assert.equal(
    resolveOrganizerGreetingName({
      profile: {},
      user: { email: "arjun@ktc.in" },
    }),
    "arjun@ktc.in"
  );

  assert.equal(resolveOrganizerGreetingName({}), "Organizer");
});
