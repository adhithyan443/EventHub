import { useMemo, useState } from "react";
import {
  cancelBooking,
  getBookingRefunds,
  retryBookingRefund,
} from "../../../api/bookingApi";
import {
  calculateCancellationDeadline,
  calculatePartialRefundEstimate,
  formatDeadlineDateTime,
  getEligibleCancellableTickets,
} from "../../../utils/cancellation";
import {
  CloseIcon,
  AlertTriangleIcon,
  CheckCircleIcon,
  RefundUndoIcon,
} from "./BookingIcons";

export default function CancelBookingModal({
  booking,
  event = null,
  tickets = [],
  initialTicketIds = null,
  onClose,
  onSuccess,
  onBookingStateChanged = null,
}) {
  const eligibleTickets = useMemo(() => getEligibleCancellableTickets(tickets), [tickets]);
  const [selectedTicketIds, setSelectedTicketIds] = useState(() => {
    if (Array.isArray(initialTicketIds) && initialTicketIds.length > 0) {
      return initialTicketIds.map((id) => String(id));
    }
    return eligibleTickets.map((t) => String(t.ID || t.id));
  });

  const [isSubmitting, setIsSubmitting] = useState(false);
  const [isRetryingRefund, setIsRetryingRefund] = useState(false);
  const [error, setError] = useState(null);
  const [gatewayFailureRecovery, setGatewayFailureRecovery] = useState(null);
  const [result, setResult] = useState(null);

  const selectedTicketObjs = useMemo(() => {
    if (eligibleTickets.length === 0) return [];
    const chosenSet = new Set(selectedTicketIds);
    return eligibleTickets.filter((t) => chosenSet.has(String(t.ID || t.id)));
  }, [eligibleTickets, selectedTicketIds]);

  const { expectedRefund, refundPolicy, refundPercentage } = useMemo(() => {
    if (!booking) {
      return { expectedRefund: 0, refundPolicy: "NO_REFUND", refundPercentage: 0 };
    }
    if (tickets.length > 0 && eligibleTickets.length > 0) {
      return calculatePartialRefundEstimate(booking, selectedTicketObjs, tickets);
    }
    return calculatePartialRefundEstimate(booking, [], []);
  }, [booking, selectedTicketObjs, tickets, eligibleTickets.length]);

  if (!booking) return null;

  const bookingId = booking.ID || booking.id;
  const bookingNumber = booking.BookingNumber || booking.booking_number || bookingId;
  const totalPaid = Number(booking.Total ?? booking.total ?? 0);

  const eventTitle =
    event?.title ||
    booking.EventTitle ||
    booking.event_title ||
    `Event Booking #${bookingNumber}`;

  const deadlineHours = Number(
    booking.CancellationDeadlineHours ??
      booking.cancellation_deadline_hours ??
      0
  );

  const deadlineDate = event?.schedule
    ? calculateCancellationDeadline(event.schedule, deadlineHours)
    : null;

  const isPartialSelection =
    tickets.length > 0 &&
    selectedTicketObjs.length > 0 &&
    selectedTicketObjs.length < tickets.length;

  const assignedSeats = booking.Seats || booking.seats || [];

  const toggleTicketSelection = (ticketId) => {
    const idStr = String(ticketId);
    setSelectedTicketIds((prev) =>
      prev.includes(idStr) ? prev.filter((item) => item !== idStr) : [...prev, idStr]
    );
  };

  const handleConfirmCancel = async () => {
    if (isSubmitting) return;
    if (eligibleTickets.length > 0 && selectedTicketIds.length === 0) {
      setError("Please select at least one ticket pass to cancel.");
      return;
    }

    setIsSubmitting(true);
    setError(null);
    setGatewayFailureRecovery(null);

    const passSpecificTickets =
      eligibleTickets.length > 0 &&
      (selectedTicketIds.length < tickets.length ||
        (Array.isArray(initialTicketIds) && initialTicketIds.length > 0));

    try {
      const response = await cancelBooking(
        bookingId,
        passSpecificTickets ? selectedTicketIds : []
      );
      const output = response?.data || {
        booking_id: bookingId,
        booking_number: bookingNumber,
        status: isPartialSelection ? "PARTIALLY_CANCELLED" : "CANCELLED",
        refund_amount: expectedRefund,
        refund_status: expectedRefund > 0 ? "SUCCESS" : "NO_REFUND",
        cancelled_at: new Date().toISOString(),
      };

      setResult(output);
    } catch (err) {
      const status = err?.response?.status;
      const backendMsg =
        err?.response?.data?.error ||
        err?.response?.data?.message ||
        err?.message ||
        "Failed to cancel booking. Please try again or contact support.";

      if (status === 502) {
        // Tickets were cancelled and inventory restored in DB, while payment gateway failed.
        if (typeof onBookingStateChanged === "function") {
          onBookingStateChanged();
        }
        try {
          const refundsRes = await getBookingRefunds(bookingId);
          const list = Array.isArray(refundsRes?.data) ? refundsRes.data : [];
          const failedRefund = list.find(
            (r) => String(r.status || r.Status || "").toUpperCase() === "FAILED"
          );
          if (failedRefund) {
            setGatewayFailureRecovery({
              refundId: failedRefund.id || failedRefund.ID,
              amount: failedRefund.amount ?? failedRefund.Amount ?? expectedRefund,
              message: backendMsg,
            });
            return;
          }
        } catch {
          // Fall through to standard error box
        }
      }

      setError(backendMsg);
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleRetryFailedRefund = async () => {
    if (!gatewayFailureRecovery?.refundId || isRetryingRefund) return;
    setIsRetryingRefund(true);
    setError(null);
    try {
      const res = await retryBookingRefund(bookingId, gatewayFailureRecovery.refundId);
      const updatedRefund = res?.data || {};
      const finalRefundStatus = String(
        updatedRefund.status || updatedRefund.Status || "PENDING"
      ).toUpperCase();

      setResult({
        booking_id: bookingId,
        booking_number: bookingNumber,
        status: isPartialSelection ? "PARTIALLY_CANCELLED" : "CANCELLED",
        refund_amount: updatedRefund.amount ?? gatewayFailureRecovery.amount ?? expectedRefund,
        refund_status: finalRefundStatus,
        refund_id: updatedRefund.gateway_refund_id || "",
        cancelled_ticket_ids: selectedTicketIds,
        remaining_ticket_count: Math.max(0, eligibleTickets.length - selectedTicketObjs.length),
        cancelled_at: updatedRefund.processed_at || new Date().toISOString(),
      });
      setGatewayFailureRecovery(null);
    } catch (err) {
      const msg =
        err?.response?.data?.error ||
        err?.response?.data?.message ||
        err?.message ||
        "Gateway retry failed. Our reconciliation worker will also retry automatically.";
      setError(msg);
    } finally {
      setIsRetryingRefund(false);
    }
  };

  const handleFinish = () => {
    if (result && typeof onSuccess === "function") {
      onSuccess(result);
    } else if (gatewayFailureRecovery && typeof onBookingStateChanged === "function") {
      onBookingStateChanged();
    }
    onClose();
  };

  const isPartialResult =
    String(result?.status || "").toUpperCase() === "PARTIALLY_CANCELLED";

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="cancel-modal-title"
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-xs animate-in fade-in duration-200"
    >
      <div className="relative w-full max-w-lg rounded-2xl bg-white p-6 sm:p-7 shadow-xl border border-slate-200 max-h-[90vh] overflow-y-auto">
        {/* Close Button */}
        <button
          type="button"
          onClick={result ? handleFinish : onClose}
          disabled={isSubmitting || isRetryingRefund}
          className="absolute right-4 top-4 p-1.5 text-slate-400 hover:text-slate-700 rounded-lg transition-colors cursor-pointer disabled:opacity-40"
          aria-label="Close modal"
        >
          <CloseIcon className="w-5 h-5" />
        </button>

        {/* Phase A: Confirmation View */}
        {!result && (
          <div>
            {/* Header */}
            <div className="flex items-start gap-3.5 mb-5">
              <div className="size-11 rounded-full bg-rose-100 text-rose-600 flex items-center justify-center shrink-0">
                <AlertTriangleIcon className="w-6 h-6" />
              </div>
              <div className="min-w-0 pr-6">
                <h3
                  id="cancel-modal-title"
                  className="font-display font-bold text-lg sm:text-xl text-ink"
                >
                  {isPartialSelection ? "Cancel Selected Ticket Passes?" : "Cancel Booking?"}
                </h3>
                <p className="mt-0.5 text-xs sm:text-sm text-[#565e74] truncate">
                  {eventTitle}
                </p>
                <p className="text-[11px] font-mono text-slate-500 mt-0.5">
                  Ref: {bookingNumber}
                </p>
              </div>
            </div>

            {/* Gateway Refund Recovery Alert (Tickets already cancelled, refund needs retry) */}
            {gatewayFailureRecovery && (
              <div className="mb-5 rounded-xl border border-amber-300 bg-amber-50 p-4 text-xs text-amber-950 space-y-3">
                <div>
                  <strong className="block font-bold text-amber-900">
                    Passes Cancelled — Refund Gateway Action Needed
                  </strong>
                  <p className="mt-1 text-amber-800 leading-relaxed">
                    Your selected ticket passes have been cancelled and returned to inventory, but the payment gateway could not complete the refund of ₹
                    {Number(gatewayFailureRecovery.amount || 0).toLocaleString("en-IN")} immediately.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={handleRetryFailedRefund}
                  disabled={isRetryingRefund}
                  className="w-full rounded-lg bg-amber-700 hover:bg-amber-800 px-4 py-2 text-xs font-semibold text-white transition-colors cursor-pointer disabled:opacity-60"
                >
                  {isRetryingRefund ? "Retrying Refund..." : "Retry Gateway Refund Now"}
                </button>
              </div>
            )}

            {/* Error Message if API fails */}
            {error && (
              <div className="mb-5 rounded-xl border border-red-200 bg-red-50/80 p-3.5 text-xs text-red-700 flex items-start gap-2.5">
                <span className="font-bold text-red-600 text-sm">⚠</span>
                <div className="flex-1">
                  <strong className="block font-semibold">Cancellation Error</strong>
                  <span>{error}</span>
                </div>
              </div>
            )}

            {/* Individual Ticket Selector when booking has multiple eligible passes */}
            {eligibleTickets.length > 1 && !gatewayFailureRecovery && (
              <div className="mb-5 rounded-xl border border-slate-200 bg-white p-3.5 space-y-2.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-semibold text-slate-800">
                    Select Passes to Cancel ({selectedTicketIds.length} of {eligibleTickets.length})
                  </span>
                  <button
                    type="button"
                    onClick={() =>
                      setSelectedTicketIds((prev) =>
                        prev.length === eligibleTickets.length
                          ? []
                          : eligibleTickets.map((t) => String(t.ID || t.id))
                      )
                    }
                    className="font-semibold text-[#00685f] hover:underline cursor-pointer"
                  >
                    {selectedTicketIds.length === eligibleTickets.length
                      ? "Clear Selection"
                      : "Select All"}
                  </button>
                </div>

                <div className="max-h-36 overflow-y-auto space-y-1.5 pr-1">
                  {eligibleTickets.map((tk, idx) => {
                    const tkId = String(tk.ID || tk.id);
                    const checked = selectedTicketIds.includes(tkId);
                    const seatLabel =
                      tk.Seat?.label ||
                      tk.seat?.label ||
                      (tk.Seat?.row_name
                        ? `Row ${tk.Seat.row_name}, Seat ${tk.Seat.seat_number}`
                        : null);
                    return (
                      <label
                        key={tkId}
                        className={`flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs cursor-pointer transition-colors ${
                          checked
                            ? "border-[#00685f]/50 bg-[#f0f9f8]"
                            : "border-slate-200 bg-slate-50/60"
                        }`}
                      >
                        <span className="flex items-center gap-2 min-w-0">
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggleTicketSelection(tkId)}
                            className="accent-[#00685f] rounded cursor-pointer"
                          />
                          <span className="font-mono font-semibold text-slate-800 truncate">
                            {tk.TicketCode || tk.ticket_code || `Pass #${idx + 1}`}
                          </span>
                          {seatLabel && (
                            <span className="rounded bg-white px-1.5 py-0.5 text-[10px] font-semibold text-[#00685f] border border-[#00685f]/20">
                              {seatLabel}
                            </span>
                          )}
                        </span>
                        <span className="font-semibold text-slate-700 shrink-0">
                          ₹{Number(tk.Price ?? tk.price ?? 0).toLocaleString("en-IN")}
                        </span>
                      </label>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Policy & Refund Calculation Card */}
            <div className="rounded-xl bg-[#f8fafc] border border-slate-200 p-4 space-y-3 text-xs sm:text-sm mb-5">
              <div className="flex items-center justify-between">
                <span className="text-[#565e74]">Cancellation Policy</span>
                <span className="font-semibold text-slate-900">
                  {refundPolicy === "FULL"
                    ? "Full Refund (100%)"
                    : refundPolicy === "PARTIAL"
                    ? `Partial Refund (${refundPercentage}%)`
                    : "No Refund"}
                </span>
              </div>

              <div className="flex items-center justify-between">
                <span className="text-[#565e74]">Total Amount Paid</span>
                <span className="font-medium text-slate-800">
                  ₹{totalPaid.toLocaleString("en-IN")}
                </span>
              </div>

              <div className="flex items-center justify-between border-t border-slate-200/80 pt-2.5">
                <span className="font-semibold text-slate-800">Expected Refund</span>
                <div className="text-right">
                  <strong
                    className={`font-display text-base font-bold ${
                      expectedRefund > 0 ? "text-emerald-700" : "text-slate-600"
                    }`}
                  >
                    ₹{expectedRefund.toLocaleString("en-IN")}
                  </strong>
                  {expectedRefund > 0 ? (
                    <span className="block text-[10px] text-emerald-600 font-medium">
                      Credited to original payment method
                    </span>
                  ) : (
                    <span className="block text-[10px] text-slate-500">
                      Non-refundable per policy
                    </span>
                  )}
                </div>
              </div>

              {deadlineDate && (
                <div className="flex items-start justify-between gap-2 border-t border-slate-200/80 pt-2.5 text-[11px] text-[#565e74]">
                  <span>Cancellation Window</span>
                  <span className="font-medium text-slate-700 text-right">
                    Allowed until {formatDeadlineDateTime(deadlineDate)}
                  </span>
                </div>
              )}
            </div>

            {/* Warning Disclaimer Box */}
            <div className="rounded-xl border border-amber-200 bg-amber-50/60 p-3.5 text-xs text-amber-900 mb-6 space-y-1.5">
              <p className="font-semibold flex items-center gap-1.5 text-amber-950">
                <span>⚠</span>
                <span>Important Consequences:</span>
              </p>
              <ul className="list-disc list-inside space-y-1 text-amber-800 text-[11px] sm:text-xs">
                <li>
                  {isPartialSelection
                    ? `Selected digital passes (${selectedTicketIds.length}) and QR codes will be permanently invalidated.`
                    : "All digital passes and QR codes in this booking will be permanently invalidated."}
                </li>
                {assignedSeats.length > 0 ? (
                  <li>
                    Cancelled seat assignments will be released immediately to open event inventory.
                  </li>
                ) : (
                  <li>
                    Cancelled admission tickets will be returned to event inventory.
                  </li>
                )}
                <li>This cancellation cannot be undone or reactivated.</li>
              </ul>
            </div>

            {/* Modal Actions */}
            <div className="flex flex-col-reverse sm:flex-row items-center justify-end gap-3 pt-2">
              <button
                type="button"
                onClick={handleFinish}
                disabled={isSubmitting || isRetryingRefund}
                className="w-full sm:w-auto px-4 py-2.5 rounded-lg border border-[#dfe5e3] bg-white text-xs sm:text-sm font-semibold text-[#565e74] hover:bg-slate-50 transition-colors cursor-pointer disabled:opacity-50"
              >
                {gatewayFailureRecovery ? "Close" : "Keep Booking"}
              </button>

              {!gatewayFailureRecovery && (
                <button
                  type="button"
                  onClick={handleConfirmCancel}
                  disabled={
                    isSubmitting ||
                    (eligibleTickets.length > 0 && selectedTicketIds.length === 0)
                  }
                  className="w-full sm:w-auto px-5 py-2.5 rounded-lg bg-[#ba1a1a] hover:bg-[#93000a] text-white text-xs sm:text-sm font-semibold shadow-xs transition-colors cursor-pointer flex items-center justify-center gap-2 disabled:opacity-60"
                >
                  {isSubmitting ? (
                    <>
                      <div className="size-4 border-2 border-white/30 border-t-white rounded-full animate-spin" />
                      <span>Processing Cancellation...</span>
                    </>
                  ) : (
                    <span>
                      {isPartialSelection
                        ? `Cancel ${selectedTicketIds.length} ${
                            selectedTicketIds.length === 1 ? "Pass" : "Passes"
                          }`
                        : "Confirm Cancellation"}
                    </span>
                  )}
                </button>
              )}
            </div>
          </div>
        )}

        {/* Phase B: Cancellation Result View */}
        {result && (
          <div>
            <div className="flex items-start gap-3.5 mb-5">
              <div className="size-11 rounded-full bg-emerald-100 text-emerald-700 flex items-center justify-center shrink-0">
                <CheckCircleIcon className="w-6 h-6" />
              </div>
              <div className="min-w-0 pr-6">
                <h3
                  id="cancel-modal-title"
                  className="font-display font-bold text-lg sm:text-xl text-ink"
                >
                  {isPartialResult
                    ? "Selected Passes Cancelled"
                    : "Booking Successfully Cancelled"}
                </h3>
                <p className="mt-0.5 text-xs sm:text-sm text-[#565e74] truncate">
                  {eventTitle}
                </p>
                <p className="text-[11px] font-mono text-slate-500 mt-0.5">
                  Ref: {result.booking_number || bookingNumber}
                </p>
              </div>
            </div>

            <div className="rounded-xl bg-[#f8fafc] border border-slate-200 p-4 space-y-3 text-xs sm:text-sm mb-5">
              <div className="flex items-center justify-between">
                <span className="text-[#565e74]">Booking Status</span>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-xs font-bold uppercase ${
                    isPartialResult
                      ? "bg-amber-100 text-amber-800"
                      : "bg-red-100 text-red-700"
                  }`}
                >
                  {result.status || "CANCELLED"}
                </span>
              </div>

              <div className="flex items-center justify-between">
                <span className="text-[#565e74]">Refund Status</span>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${
                    result.refund_status === "SUCCESS"
                      ? "bg-emerald-100 text-emerald-800"
                      : result.refund_status === "PENDING" ||
                        result.refund_status === "PROCESSING"
                      ? "bg-amber-100 text-amber-800"
                      : result.refund_status === "FAILED"
                      ? "bg-red-100 text-red-700"
                      : "bg-slate-100 text-slate-700"
                  }`}
                >
                  {result.refund_status || "COMPLETED"}
                </span>
              </div>

              <div className="flex items-center justify-between border-t border-slate-200/80 pt-2.5">
                <span className="text-[#565e74]">Refund Amount</span>
                <strong className="font-display text-base font-bold text-slate-900">
                  ₹{Number(result.refund_amount || 0).toLocaleString("en-IN")}
                </strong>
              </div>

              {result.refund_id && (
                <div className="flex items-center justify-between border-t border-slate-200/80 pt-2.5 text-[11px]">
                  <span className="text-[#565e74]">Refund Transaction ID</span>
                  <code className="font-mono text-slate-800 font-semibold bg-white px-2 py-0.5 rounded border border-slate-200">
                    {result.refund_id}
                  </code>
                </div>
              )}
            </div>

            <div className="rounded-xl bg-[#eef1ff] p-4 text-xs text-[#3d4947] mb-6 flex items-start gap-3">
              <RefundUndoIcon className="w-5 h-5 text-[#00685f] shrink-0 mt-0.5" />
              <div className="space-y-1">
                {result.refund_status === "SUCCESS" && (
                  <p>
                    A refund of{" "}
                    <strong>
                      ₹{Number(result.refund_amount || 0).toLocaleString("en-IN")}
                    </strong>{" "}
                    has been initiated. Funds will reflect in your original payment
                    method within <strong>3–5 business days</strong>.
                  </p>
                )}
                {(result.refund_status === "PENDING" ||
                  result.refund_status === "PROCESSING") && (
                  <p>
                    Your refund request is currently being processed by the
                    payment gateway. It will be credited shortly.
                  </p>
                )}
                {(result.refund_status === "NO_REFUND" ||
                  Number(result.refund_amount || 0) === 0) && (
                  <p>
                    Cancellation completed. As per the event cancellation policy,
                    no refund is eligible.
                  </p>
                )}
                <p className="text-[11px] text-[#565e74]">
                  {isPartialResult
                    ? `Cancelled ${result.cancelled_ticket_ids?.length || 1} pass(es); ${
                        result.remaining_ticket_count ?? 0
                      } active pass(es) remain valid.`
                    : "All ticket passes for this booking are now void for event entry."}
                </p>
              </div>
            </div>

            <div className="flex justify-end pt-2">
              <button
                type="button"
                onClick={handleFinish}
                className="w-full sm:w-auto px-6 py-2.5 rounded-lg bg-[#00685f] hover:bg-[#00544c] text-white text-xs sm:text-sm font-semibold shadow-xs transition-colors cursor-pointer"
              >
                Done
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
