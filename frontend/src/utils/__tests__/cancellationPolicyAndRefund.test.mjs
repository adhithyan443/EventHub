import test from "node:test";
import assert from "node:assert/strict";

import {
  checkCancellationEligibility,
  getEligibleCancellableTickets,
  calculatePartialRefundEstimate,
  summarizeBookingRefunds,
} from "../cancellation.js";

test("checkCancellationEligibility supports PARTIALLY_CANCELLED bookings with remaining VALID tickets", () => {
  const futureSchedule = {
    event_date: new Date(Date.now() + 72 * 60 * 60 * 1000).toISOString(),
  };
  const booking = {
    status: "PARTIALLY_CANCELLED",
    cancellation_allowed: true,
    cancellation_deadline_hours: 12,
    refund_policy: "PARTIAL",
    refund_percentage: 80,
    subtotal: 1000,
    total: 1100,
  };
  const tickets = [
    { id: "tk-1", status: "CANCELLED", price: 500 },
    { id: "tk-2", status: "VALID", price: 500 },
  ];

  const result = checkCancellationEligibility(booking, futureSchedule, tickets);
  assert.equal(result.eligible, true);
  assert.equal(result.eligibleTicketCount, 1);
  // 50% of 1100 = 550 * 80% = 440
  assert.equal(result.expectedRefund, 440);
});

test("checkCancellationEligibility blocks when all tickets are USED or CANCELLED or deadline passed", () => {
  const futureSchedule = {
    event_date: new Date(Date.now() + 72 * 60 * 60 * 1000).toISOString(),
  };
  const pastDeadlineSchedule = {
    event_date: new Date(Date.now() + 2 * 60 * 60 * 1000).toISOString(),
  };
  const booking = {
    status: "CONFIRMED",
    cancellation_allowed: true,
    cancellation_deadline_hours: 24,
    refund_policy: "FULL",
    total: 500,
  };

  assert.equal(
    checkCancellationEligibility(booking, futureSchedule, [{ id: "tk-1", status: "USED" }]).eligible,
    false
  );
  assert.equal(
    checkCancellationEligibility(booking, futureSchedule, [{ id: "tk-1", status: "CANCELLED" }]).eligible,
    false
  );
  assert.equal(
    checkCancellationEligibility(booking, pastDeadlineSchedule, [{ id: "tk-1", status: "VALID" }]).eligible,
    false
  );
});

test("getEligibleCancellableTickets and calculatePartialRefundEstimate compute proportional refunds", () => {
  const tickets = [
    { id: "t1", status: "VALID", price: 300 },
    { id: "t2", status: "VALID", price: 700 },
    { id: "t3", status: "USED", price: 500 },
  ];
  const eligible = getEligibleCancellableTickets(tickets);
  assert.deepEqual(
    eligible.map((t) => t.id),
    ["t1", "t2"]
  );

  const booking = {
    subtotal: 1500,
    total: 1650,
    refund_policy: "PARTIAL",
    refund_percentage: 50,
  };
  // Selecting t1 (300/1500 = 20% of 1650 = 330) * 50% = 165
  const est = calculatePartialRefundEstimate(booking, [tickets[0]], tickets);
  assert.equal(est.expectedRefund, 165);

  const noRefundEst = calculatePartialRefundEstimate(
    { ...booking, refund_policy: "NO_REFUND", refund_percentage: 0 },
    [tickets[0]],
    tickets
  );
  assert.equal(noRefundEst.expectedRefund, 0);
});

test("summarizeBookingRefunds aggregates SUCCESS, FAILED, and in-flight refunds accurately", () => {
  const summary = summarizeBookingRefunds([
    { id: "r1", status: "SUCCESS", amount: 440 },
    { id: "r2", status: "FAILED", amount: 220 },
    { id: "r3", status: "PROCESSING", amount: 110 },
  ]);

  assert.equal(summary.totalRefunded, 440);
  assert.equal(summary.hasFailedRefund, true);
  assert.equal(summary.hasInFlightRefund, true);
  assert.equal(summary.latestRefund.id, "r1");
});
