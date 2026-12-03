import { useEffect, useState } from "react";
import { CloseIcon, RefundUndoIcon } from "./BookingIcons";
import { getBookingRefunds, retryBookingRefund } from "../../../api/bookingApi";
import notify from "../../../utils/toast";

const statusBadgeStyles = {
  SUCCESS: "bg-emerald-100 text-emerald-800",
  PENDING: "bg-amber-100 text-amber-800",
  PROCESSING: "bg-amber-100 text-amber-800",
  FAILED: "bg-red-100 text-red-700",
  NO_REFUND: "bg-slate-100 text-slate-700",
};

export default function RefundDetailsModal({ booking, onClose, onRefundUpdated = null }) {
  const [refunds, setRefunds] = useState([]);
  const [loading, setLoading] = useState(Boolean(booking?.bookingUuid));
  const [error, setError] = useState(null);
  const [retryingId, setRetryingId] = useState(null);

  useEffect(() => {
    let cancelled = false;
    if (!booking?.bookingUuid) {
      return undefined;
    }

    async function loadRefunds() {
      try {
        const res = await getBookingRefunds(booking.bookingUuid);
        if (!cancelled) {
          setRefunds(Array.isArray(res?.data) ? res.data : []);
          setError(null);
        }
      } catch (err) {
        if (!cancelled) {
          setError(
            err?.response?.data?.error ||
              err?.response?.data?.message ||
              err?.message ||
              "Failed to retrieve refund records."
          );
        }
      } finally {
        if (!cancelled) {
          setLoading(false);
        }
      }
    }

    loadRefunds();
    return () => {
      cancelled = true;
    };
  }, [booking?.bookingUuid]);

  if (!booking) return null;

  const handleRetryRefund = async (refundId) => {
    if (!refundId || retryingId) return;
    setRetryingId(refundId);
    try {
      const res = await retryBookingRefund(booking.bookingUuid, refundId);
      const updated = res?.data;
      if (updated) {
        setRefunds((prev) =>
          prev.map((item) =>
            (item.id || item.ID) === refundId ? updated : item
          )
        );
      }
      notify.success("Refund retry processed.");
      if (typeof onRefundUpdated === "function") {
        onRefundUpdated();
      }
    } catch (err) {
      notify.error(
        err?.response?.data?.error ||
          err?.response?.data?.message ||
          err?.message ||
          "Gateway retry failed. Please try again shortly."
      );
    } finally {
      setRetryingId(null);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="refund-modal-title"
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-xs animate-in fade-in duration-200"
    >
      <div className="relative w-full max-w-lg rounded-2xl bg-white p-6 shadow-xl border border-slate-200 max-h-[90vh] overflow-y-auto">
        <button
          type="button"
          onClick={onClose}
          className="absolute right-4 top-4 p-1.5 text-slate-400 hover:text-slate-700 rounded-lg transition-colors cursor-pointer"
          aria-label="Close modal"
        >
          <CloseIcon className="w-5 h-5" />
        </button>

        <div className="flex items-center gap-3 mb-4">
          <div className="h-10 w-10 rounded-full bg-[#ffdad6] text-[#93000a] flex items-center justify-center">
            <RefundUndoIcon className="w-5 h-5" />
          </div>
          <div>
            <h3 id="refund-modal-title" className="font-display font-bold text-lg text-ink">
              Refund Details
            </h3>
            <p className="text-xs text-slate-500 font-mono">
              Booking Ref: {booking.id}
            </p>
          </div>
        </div>

        <div className="mb-4 rounded-xl bg-[#f8fafc] border border-slate-200/80 p-3.5 text-xs flex items-center justify-between gap-3">
          <span className="text-slate-500">Event</span>
          <span className="font-semibold text-slate-900 truncate max-w-[260px]">
            {booking.title}
          </span>
        </div>

        {loading && (
          <div className="py-8 flex flex-col items-center gap-2 text-xs text-slate-500">
            <div className="size-6 border-2 border-[#00685f]/30 border-t-[#00685f] rounded-full animate-spin" />
            <span>Loading authoritative refund records...</span>
          </div>
        )}

        {!loading && error && (
          <div className="mb-4 rounded-xl border border-red-200 bg-red-50 p-3 text-xs text-red-700">
            {error}
          </div>
        )}

        {!loading && !error && refunds.length === 0 && (
          <div className="rounded-xl bg-[#f8fafc] border border-slate-200/80 p-4 space-y-2 text-xs text-slate-600">
            <div className="flex items-center justify-between">
              <span className="text-slate-500">Refund Status</span>
              <span className="rounded-full px-2.5 py-0.5 font-semibold bg-slate-100 text-slate-700">
                NO_REFUND
              </span>
            </div>
            <p>
              No refund transaction is recorded for this booking (non-refundable policy or zero amount).
            </p>
          </div>
        )}

        {!loading && !error && refunds.length > 0 && (
          <div className="space-y-3">
            {refunds.map((ref) => {
              const refId = ref.id || ref.ID;
              const status = String(ref.status || ref.Status || "PENDING").toUpperCase();
              const amount = Number(ref.amount ?? ref.Amount ?? 0);
              const gatewayId = ref.gateway_refund_id || ref.GatewayRefundID || "";
              const reason = ref.reason || ref.Reason || "CUSTOMER_CANCELLATION";
              const processedAt = ref.processed_at || ref.ProcessedAt || ref.updated_at || ref.UpdatedAt;

              return (
                <div
                  key={refId}
                  className="rounded-xl bg-[#f8fafc] border border-slate-200/80 p-4 space-y-2.5 text-xs"
                >
                  <div className="flex items-center justify-between">
                    <span className="text-slate-500">Refund Status</span>
                    <span
                      className={`px-2.5 py-0.5 rounded-full font-semibold ${
                        statusBadgeStyles[status] || "bg-slate-100 text-slate-700"
                      }`}
                    >
                      {status}
                    </span>
                  </div>

                  <div className="flex items-center justify-between">
                    <span className="text-slate-500">Refund Amount</span>
                    <span className="font-bold text-slate-900 text-sm">
                      ₹{amount.toLocaleString("en-IN")}
                    </span>
                  </div>

                  <div className="flex items-center justify-between">
                    <span className="text-slate-500">Reason</span>
                    <span className="text-slate-700 font-medium">{reason}</span>
                  </div>

                  {gatewayId && (
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-slate-500">Gateway Ref</span>
                      <code className="font-mono text-slate-800 bg-white px-2 py-0.5 rounded border border-slate-200">
                        {gatewayId}
                      </code>
                    </div>
                  )}

                  {processedAt && (
                    <div className="flex items-center justify-between">
                      <span className="text-slate-500">Updated</span>
                      <span className="text-slate-700">
                        {new Date(processedAt).toLocaleString("en-IN")}
                      </span>
                    </div>
                  )}

                  {status === "FAILED" && (
                    <button
                      type="button"
                      onClick={() => handleRetryRefund(refId)}
                      disabled={retryingId === refId}
                      className="mt-2 w-full rounded-lg bg-[#ba1a1a] hover:bg-[#93000a] px-3 py-2 text-xs font-semibold text-white transition-colors cursor-pointer disabled:opacity-60"
                    >
                      {retryingId === refId ? "Retrying Refund..." : "Retry Failed Refund"}
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        )}

        <p className="mt-4 text-xs text-slate-500 leading-relaxed bg-slate-50 p-3 rounded-lg border border-slate-100">
          Successful gateway refunds typically settle back to your original payment method within 3–5 working days.
        </p>

        <div className="mt-6 flex justify-end">
          <button
            type="button"
            onClick={onClose}
            className="w-full sm:w-auto px-5 py-2.5 rounded-lg bg-[#00685f] hover:bg-[#00544c] text-white font-semibold text-sm transition-colors cursor-pointer"
          >
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
