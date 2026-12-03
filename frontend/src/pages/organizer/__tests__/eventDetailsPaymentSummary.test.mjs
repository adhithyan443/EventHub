import test from "node:test";
import assert from "node:assert/strict";

import {
  extractOrganizerEventPaymentSummaries,
  findEventPaymentSummaryById,
  normalizeAdminOverallPaymentSummary,
  resolveAdminOverallSummaryState,
  resolvePaymentSummaryDisplayState,
} from "../../../utils/paymentSummary.js";

test("extractOrganizerEventPaymentSummaries unwraps nested data.summaries envelope", () => {
  const response = {
    success: true,
    data: {
      summaries: [
        { event_id: "evt-1", gross_captured_amount: 1200 },
        { event_id: "evt-2", gross_captured_amount: 4500 },
      ],
    },
  };

  const summaries = extractOrganizerEventPaymentSummaries(response);
  assert.equal(summaries.length, 2);
  assert.equal(summaries[1].event_id, "evt-2");
});

test("findEventPaymentSummaryById matches exact eventId and never falls back to summaries[0]", () => {
  const response = {
    success: true,
    data: {
      summaries: [
        {
          event_id: "other-event-1",
          tickets_sold: 10,
          gross_captured_amount: 5000,
        },
        {
          event_id: "target-event-2",
          tickets_sold: 3,
          gross_captured_amount: 1500,
          total_refunded_amount: 500,
          net_captured_amount: 1000,
          platform_fees: 100,
          organizer_earnings: 900,
        },
      ],
    },
  };

  const matched = findEventPaymentSummaryById(response, "target-event-2");
  assert.ok(matched);
  assert.equal(matched.event_id, "target-event-2");
  assert.equal(matched.gross_captured_amount, 1500);
  assert.equal(matched.total_refunded_amount, 500);
  assert.equal(matched.net_captured_amount, 1000);

  const missing = findEventPaymentSummaryById(response, "non-existent-event");
  assert.equal(missing, null, "must return null when target eventId is absent, not summaries[0]");
});

test("empty successful summaries response maps to genuine zero sales state", () => {
  const emptyResponse = {
    success: true,
    data: {
      summaries: [],
    },
  };

  const match = findEventPaymentSummaryById(emptyResponse, "evt-zero");
  assert.equal(match, null);

  const display = resolvePaymentSummaryDisplayState({
    isPreview: false,
    loading: false,
    error: null,
    paymentSummary: match,
  });

  assert.equal(display.status, "empty");
  assert.equal(display.error, null);
  assert.equal(display.summary.gross_captured_amount, 0);
  assert.equal(display.summary.total_refunded_amount, 0);
  assert.equal(display.summary.net_captured_amount, 0);
  assert.equal(display.summary.tickets_sold, 0);
});

test("API failure produces unavailable error state rather than fabricated zero revenue", () => {
  const display = resolvePaymentSummaryDisplayState({
    isPreview: false,
    loading: false,
    error: "Service temporarily unavailable",
    paymentSummary: null,
  });

  assert.equal(display.status, "error");
  assert.equal(display.summary, null);
  assert.equal(display.error, "Service temporarily unavailable");
});

test("preview and loading states preserve expected UI states without errors", () => {
  const preview = resolvePaymentSummaryDisplayState({ isPreview: true });
  assert.equal(preview.status, "preview");
  assert.equal(preview.summary, null);

  const loading = resolvePaymentSummaryDisplayState({ loading: true });
  assert.equal(loading.status, "loading");
  assert.equal(loading.summary, null);
});

test("exceptional captures remain separated from organizer-eligible revenue in empty and ready states", () => {
  const empty = resolvePaymentSummaryDisplayState({ paymentSummary: null });
  assert.equal(empty.summary.exceptional_captured_amount, 0);
  assert.equal(empty.summary.exceptional_refunded_amount, 0);

  const ready = resolvePaymentSummaryDisplayState({
    paymentSummary: {
      event_id: "evt-dup",
      gross_captured_amount: 1000,
      total_refunded_amount: 0,
      net_captured_amount: 1000,
      exceptional_captured_amount: 1000,
      exceptional_refunded_amount: 1000,
    },
  });
  assert.equal(ready.status, "ready");
  assert.equal(ready.summary.net_captured_amount, 1000);
  assert.equal(ready.summary.exceptional_captured_amount, 1000);
  assert.equal(ready.summary.exceptional_refunded_amount, 1000);
});

test("admin overall summary state separates API errors and missing data from genuine zero revenue", () => {
  const errorState = resolveAdminOverallSummaryState({
    loading: false,
    error: "Internal Server Error",
    overallSummary: null,
  });
  assert.equal(errorState.status, "error");
  assert.equal(errorState.summary, null);

  const missingState = resolveAdminOverallSummaryState({
    loading: false,
    error: "",
    overallSummary: null,
  });
  assert.equal(missingState.status, "unavailable");
  assert.equal(missingState.summary, null);

  const normalized = normalizeAdminOverallPaymentSummary({
    total_events: 2,
    gross_captured_amount: "5000.00",
    total_refunded_amount: "1000.00",
    net_captured_amount: "4000.00",
    exceptional_captured_amount: "1000.00",
    exceptional_refunded_amount: "1000.00",
    currency: "INR",
    refund_required_count: 1,
    unallocated_captured_count: 0,
  });
  const readyState = resolveAdminOverallSummaryState({
    loading: false,
    error: "",
    overallSummary: normalized,
  });
  assert.equal(readyState.status, "ready");
  assert.equal(readyState.summary.net_captured_amount, "4000.00");
  assert.equal(readyState.summary.exceptional_captured_amount, "1000.00");
  assert.equal(readyState.summary.exceptional_refunded_amount, "1000.00");
});
