import { useNavigate } from "react-router-dom";
import StatusBadge from "./StatusBadge";
import ProgressBar from "./ProgressBar";
import {
  CalendarDetailIcon,
  ClockIcon,
  MapPinDetailIcon,
  RupeeIcon,
  TicketDetailIcon,
  CheckCircleIcon,
} from "./OrganizerEventsIcons";
import { formatCurrency } from "../../../utils/formatters";
import { resolvePaymentSummaryDisplayState } from "../../../utils/paymentSummary";
import { getEffectiveEventStatus } from "../../../utils/eventLifecycle";
import { ORGANIZER_ROUTES } from "../../../constants/eventConstants";

export default function EventDetailsContent({
  event,
  isPreview = false,
  rightColumnExtra = null,
  paymentSummary = null,
  loadingPaymentSummary = false,
  paymentSummaryError = null,
  onRetryPaymentSummary = null,
}) {
  const navigate = useNavigate();
  const eventData = event?.Event || {};
  const schedule = event?.Schedule || {};
  const venue = event?.Venue || {};
  const setting = event?.Setting || {};
  const cancellation = event?.Cancellation || {};
  const contact = event?.Contact || {};
  const ticketTypes = event?.TicketTypes || [];
  const statistics = event?.Statistics || {};
  const seatLayout = event?.SeatLayout || event?.seat_layout || event?.seatLayout;

  const layoutSections = seatLayout?.Sections || seatLayout?.sections || [];
  const rawColumns = seatLayout?.Columns || seatLayout?.columns || [];
  const layoutColumns = Array.isArray(rawColumns)
    ? [...rawColumns].sort(
        (a, b) =>
          Number(a.OrderIndex ?? a.order_index ?? 0) -
          Number(b.OrderIndex ?? b.order_index ?? 0)
      )
    : [];

  const isSeated =
    String(setting?.SeatLayoutType || "").toUpperCase() === "SEATED";

  const formatDate = (dateValue) => {
    if (!dateValue) return "N/A";
    const date = new Date(dateValue);
    if (Number.isNaN(date.getTime())) return dateValue;
    return date.toLocaleDateString("en-IN", {
      day: "2-digit",
      month: "short",
      year: "numeric",
    });
  };

  const formatTime = (timeValue) => {
    if (!timeValue) return "N/A";
    const [hours, minutes] = timeValue.split(":");
    if (hours === undefined || minutes === undefined) return timeValue;
    const date = new Date();
    date.setHours(Number(hours), Number(minutes), 0, 0);
    return date.toLocaleTimeString("en-IN", {
      hour: "numeric",
      minute: "2-digit",
      hour12: true,
    });
  };

  const formatTimeRange = () => {
    if (schedule?.IsAllDay) return "All Day";
    if (!schedule?.StartTime && !schedule?.EndTime) return "N/A";
    return `${formatTime(schedule?.StartTime)} - ${formatTime(schedule?.EndTime)}`;
  };

  const calculateDuration = () => {
    if (!schedule?.StartTime || !schedule?.EndTime) return "";
    const [startHours, startMinutes] = schedule.StartTime.split(":").map(Number);
    const [endHours, endMinutes] = schedule.EndTime.split(":").map(Number);
    if (
      Number.isNaN(startHours) ||
      Number.isNaN(startMinutes) ||
      Number.isNaN(endHours) ||
      Number.isNaN(endMinutes)
    ) {
      return "";
    }
    let startTotalMinutes = startHours * 60 + startMinutes;
    let endTotalMinutes = endHours * 60 + endMinutes;
    if (endTotalMinutes < startTotalMinutes) endTotalMinutes += 24 * 60;
    const durationMinutes = endTotalMinutes - startTotalMinutes;
    const hours = Math.floor(durationMinutes / 60);
    const minutes = durationMinutes % 60;
    if (hours === 0) return `${minutes} min`;
    if (minutes === 0) return `${hours} hr`;
    return `${hours} hr ${minutes} min`;
  };

  const parseHighlights = (value) => {
    if (!value) return [];
    return value
      .split("\n")
      .map((item) => item.trim())
      .filter(Boolean);
  };

  const getTicketStatus = (ticket) => {
    if (ticket.Status === "SOLD_OUT" || ticket.AvailableQuantity <= 0) {
      return "Sold Out";
    }
    const soldPercentage =
      ticket.TotalQuantity > 0
        ? (ticket.SoldQuantity / ticket.TotalQuantity) * 100
        : 0;
    if (soldPercentage >= 80) return "Selling Fast";
    return "Available";
  };

  const getCancellationDeadline = () => {
    if (!cancellation) return "N/A";
    if (!cancellation.CancellationAllowed) return "Not Allowed";
    if (!cancellation.CancellationDeadlineHours) return "N/A";
    return `${cancellation.CancellationDeadlineHours} hours before event`;
  };

  const getRefundPolicyLabel = () => {
    if (!cancellation || !cancellation.CancellationAllowed) return "Non-refundable";
    if (cancellation.RefundPolicy === "FULL") return "Full Refund";
    if (cancellation.RefundPolicy === "PARTIAL") {
      return `Partial Refund${
        cancellation.RefundPercentage !== undefined
          ? ` (${cancellation.RefundPercentage}%)`
          : ""
      }`;
    }
    return "Non-refundable";
  };

  const paymentDisplay = resolvePaymentSummaryDisplayState({
    isPreview,
    loading: loadingPaymentSummary,
    error: paymentSummaryError,
    paymentSummary,
  });
  const summaryData = paymentDisplay.summary;

  const ticketCapacity =
    statistics?.TicketCapacity ??
    ticketTypes.reduce(
      (total, ticket) => total + Number(ticket.TotalQuantity || 0),
      0
    );

  const ticketsSold =
    paymentDisplay.status === "ready"
      ? Number(summaryData?.tickets_sold ?? 0)
      : statistics?.TicketsSold ??
        ticketTypes.reduce(
          (total, ticket) => total + Number(ticket.SoldQuantity || 0),
          0
        );

  const percentageSold =
    statistics?.PercentageSold ??
    (ticketCapacity > 0 ? Math.round((ticketsSold / ticketCapacity) * 100) : 0);

  const highlights = parseHighlights(eventData?.Highlights);

  return (
    <div className="flex flex-col gap-6 w-full animate-fade-in">
      {/* Main Title & Status Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 bg-white border border-[#bcc9c6] rounded-xl p-4 sm:p-6 shadow-2xs">
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-3 flex-wrap">
            <h1 className="text-xl sm:text-2xl lg:text-3xl font-bold text-[#141b2b]">
              {eventData.Title || "Untitled Event"}
            </h1>
            <StatusBadge status={getEffectiveEventStatus(eventData)} />
          </div>

          <p className="text-xs sm:text-sm text-[#565e74]">
            Event ID:{" "}
            <span className="font-mono text-[#141b2b]">
              {eventData.ID || (isPreview ? "Draft Preview — Not Yet Created" : "N/A")}
            </span>{" "}
            • Created on {formatDate(eventData.CreatedAt || new Date().toISOString())}
          </p>
        </div>

        <div className="flex items-center gap-2 self-start sm:self-auto flex-wrap">
          <span className="bg-[#f1f3ff] text-[#565e74] text-xs font-semibold px-3 py-1.5 rounded-md uppercase tracking-wider">
            {eventData.Visibility || "PUBLIC"}
          </span>

          <span className="bg-[#00685f]/10 text-[#00685f] text-xs font-semibold px-3 py-1.5 rounded-md uppercase tracking-wider">
            {eventData.CategoryName || "Uncategorized"}
          </span>
        </div>
      </div>

      {/* Key Metrics Grid (4 Bento Cards) */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        {/* Total Revenue */}
        <div className="bg-white border border-[#bcc9c6] rounded-xl p-4 sm:p-5 shadow-2xs flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
              Total Revenue
            </span>
            <div className="size-8 rounded-lg bg-[#00685f]/10 flex items-center justify-center text-[#00685f]">
              <RupeeIcon className="size-4" />
            </div>
          </div>

          <div className="flex flex-col">
            <span
              className={`text-2xl sm:text-3xl font-bold ${
                paymentDisplay.status === "error"
                  ? "text-[#ba1a1a]"
                  : "text-[#141b2b]"
              }`}
            >
              {paymentDisplay.status === "loading"
                ? "—"
                : paymentDisplay.status === "error"
                ? "Unavailable"
                : formatCurrency(summaryData?.gross_captured_amount ?? 0)}
            </span>
            <span className="text-xs text-[#565e74] mt-0.5">
              {paymentDisplay.status === "preview"
                ? "Pre-launch estimate"
                : paymentDisplay.status === "loading"
                ? "Loading financial summary..."
                : paymentDisplay.status === "error"
                ? "Financial summary unavailable"
                : paymentDisplay.status === "ready"
                ? `Net Captured: ${formatCurrency(
                    summaryData?.net_captured_amount ?? 0
                  )} · Earnings: ${formatCurrency(
                    summaryData?.organizer_earnings ?? 0
                  )}`
                : "No ticket sales recorded yet"}
            </span>
          </div>
        </div>

        {/* Tickets Sold */}
        <div className="bg-white border border-[#bcc9c6] rounded-xl p-4 sm:p-5 shadow-2xs flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
              Tickets Sold
            </span>
            <div className="size-8 rounded-lg bg-[#dce2f7] flex items-center justify-center text-[#00685f]">
              <TicketDetailIcon className="size-4 text-[#00685f]" />
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <div className="flex items-baseline justify-between">
              <span className="text-2xl sm:text-3xl font-bold text-[#141b2b]">
                {ticketsSold}
                <span className="text-sm font-normal text-[#565e74]">
                  {" "}
                  / {ticketCapacity.toLocaleString()}
                </span>
              </span>
              <span className="text-xs font-bold text-[#00685f]">
                {percentageSold}%
              </span>
            </div>
            <ProgressBar pct={percentageSold} />
          </div>
        </div>

        {/* Date & Schedule */}
        <div className="bg-white border border-[#bcc9c6] rounded-xl p-4 sm:p-5 shadow-2xs flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
              Event Date
            </span>
            <div className="size-8 rounded-lg bg-[#f1f3ff] flex items-center justify-center text-[#141b2b]">
              <CalendarDetailIcon className="size-4 text-[#141b2b]" />
            </div>
          </div>

          <div className="flex flex-col">
            <span className="text-xl sm:text-2xl font-bold text-[#141b2b]">
              {formatDate(schedule?.EventDate)}
            </span>
            <span className="text-xs text-[#565e74] mt-0.5">
              {formatTimeRange()}
            </span>
          </div>
        </div>

        {/* Venue & Location */}
        <div className="bg-white border border-[#bcc9c6] rounded-xl p-4 sm:p-5 shadow-2xs flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
              Location / City
            </span>
            <div className="size-8 rounded-lg bg-[#f1f3ff] flex items-center justify-center text-[#141b2b]">
              <MapPinDetailIcon className="size-4 text-[#141b2b]" />
            </div>
          </div>

          <div className="flex flex-col">
            <span className="text-xl sm:text-2xl font-bold text-[#141b2b] truncate">
              {venue?.Name || (eventData.EventType === "ONLINE" ? "Online Event" : "Physical Venue")}
            </span>
            <span className="text-xs text-[#565e74] mt-0.5 truncate">
              {venue?.City ||
                (eventData.EventType === "ONLINE"
                  ? "Virtual Stream"
                  : "Location unavailable")}
            </span>
          </div>
        </div>
      </div>

      {/* Main 2-Column Content Grid */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-8 items-start">
        {/* Left Column (8 cols): Banner, Overview, Ticket Tiers, Guidelines */}
        <div className="lg:col-span-8 flex flex-col gap-6">
          {/* Banner & Description Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl overflow-hidden shadow-2xs">
            <div className="h-56 sm:h-72 w-full bg-gray-100 relative">
              {eventData.BannerImageURL ? (
                <img
                  src={eventData.BannerImageURL}
                  alt={eventData.Title || "Event banner"}
                  className="size-full object-cover"
                />
              ) : (
                <div className="size-full flex items-center justify-center text-sm text-[#565e74]">
                  No event banner uploaded
                </div>
              )}

              <div className="absolute top-4 left-4 flex gap-2">
                <span className="bg-[#00685f] text-white text-[11px] font-bold px-3 py-1 rounded-full uppercase tracking-wider shadow-sm">
                  {eventData.CategoryName || "Uncategorized"}
                </span>

                <span className="bg-white/90 backdrop-blur-xs text-[#141b2b] text-[11px] font-bold px-3 py-1 rounded-full shadow-sm">
                  {eventData.AgeRestriction
                    ? `${eventData.AgeRestriction}+`
                    : "All Ages"}
                </span>
              </div>
            </div>

            <div className="p-5 sm:p-6 flex flex-col gap-4">
              <h2 className="text-xl font-bold text-[#141b2b]">
                About This Event
              </h2>

              <p className="text-sm text-[#565e74] leading-relaxed whitespace-pre-line">
                {eventData.Description || "No description available."}
              </p>

              {/* Highlights */}
              {highlights.length > 0 && (
                <div className="mt-2 pt-4 border-t border-[#bcc9c6]/40 flex flex-col gap-2.5">
                  <h3 className="text-xs font-bold text-[#141b2b] uppercase tracking-wider">
                    Key Highlights
                  </h3>

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    {highlights.map((highlight, index) => (
                      <div
                        key={index}
                        className="flex items-start gap-2 text-xs sm:text-sm text-[#565e74]"
                      >
                        <CheckCircleIcon className="size-4 text-[#00685f] shrink-0 mt-0.5" />
                        <span>{highlight}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* Financial Performance & Revenue Card */}
          {!isPreview && (
            <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-4">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3 border-b border-[#bcc9c6]/40">
                <div className="flex flex-col">
                  <h2 className="text-lg font-bold text-[#141b2b]">
                    Financial Performance & Revenue
                  </h2>
                  <span className="text-xs text-[#565e74]">
                    Event-scoped ledger allocation and payment metrics
                  </span>
                </div>

                {eventData?.ID && (
                  <button
                    type="button"
                    onClick={() =>
                      navigate(
                        `${ORGANIZER_ROUTES.PAYMENTS}?event_id=${eventData.ID}&view=ALL_PAYMENTS`
                      )
                    }
                    className="text-xs font-semibold text-[#00685f] hover:underline flex items-center gap-1 self-start sm:self-auto cursor-pointer"
                  >
                    <span>View Event Transactions</span>
                    <span>→</span>
                  </button>
                )}
              </div>

              {paymentDisplay.status === "error" ? (
                <div className="p-4 bg-[#ba1a1a]/5 border border-[#ba1a1a]/30 rounded-lg flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                  <div className="flex flex-col gap-0.5">
                    <span className="text-sm font-semibold text-[#ba1a1a]">
                      Financial metrics unavailable
                    </span>
                    <span className="text-xs text-[#565e74]">
                      {paymentDisplay.error}
                    </span>
                  </div>
                  {typeof onRetryPaymentSummary === "function" && (
                    <button
                      type="button"
                      onClick={onRetryPaymentSummary}
                      className="px-3 py-1.5 rounded-lg bg-white border border-[#ba1a1a]/40 text-xs font-semibold text-[#ba1a1a] hover:bg-[#ba1a1a]/10 transition-colors self-start sm:self-auto cursor-pointer"
                    >
                      Retry
                    </button>
                  )}
                </div>
              ) : (
                <>
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
                    <div className="p-4 bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-lg flex flex-col justify-between">
                      <span className="text-xs font-medium text-[#565e74]">
                        Gross Captured Revenue
                      </span>
                      <span className="text-xl font-bold text-[#141b2b] mt-1">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : formatCurrency(
                              summaryData?.gross_captured_amount ?? 0
                            )}
                      </span>
                      <span className="text-[11px] text-[#565e74] mt-1">
                        Total attendee payments
                      </span>
                    </div>

                    <div className="p-4 bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-lg flex flex-col justify-between">
                      <span className="text-xs font-medium text-[#565e74]">
                        Total Refunded
                      </span>
                      <span className="text-xl font-bold text-purple-700 mt-1">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : formatCurrency(
                              summaryData?.total_refunded_amount ?? 0
                            )}
                      </span>
                      <span className="text-[11px] text-[#565e74] mt-1">
                        Successful refunds issued
                      </span>
                    </div>

                    <div className="p-4 bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-lg flex flex-col justify-between">
                      <span className="text-xs font-medium text-[#565e74]">
                        Net Captured Revenue
                      </span>
                      <span className="text-xl font-bold text-[#141b2b] mt-1">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : formatCurrency(
                              summaryData?.net_captured_amount ?? 0
                            )}
                      </span>
                      <span className="text-[11px] text-[#565e74] mt-1">
                        Gross captured minus refunds
                      </span>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                    <div className="p-4 bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-lg flex flex-col justify-between">
                      <span className="text-xs font-medium text-[#565e74]">
                        Platform Service Fee
                      </span>
                      <span className="text-xl font-bold text-[#ba1a1a] mt-1">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : formatCurrency(summaryData?.platform_fees ?? 0)}
                      </span>
                      <span className="text-[11px] text-[#565e74] mt-1">
                        Platform commission
                      </span>
                    </div>

                    <div className="p-4 bg-emerald-50/70 border border-emerald-200/60 rounded-lg flex flex-col justify-between">
                      <span className="text-xs font-medium text-emerald-800">
                        Organizer Allocated Earnings
                      </span>
                      <span className="text-xl font-bold text-emerald-900 mt-1">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : formatCurrency(summaryData?.organizer_earnings ?? 0)}
                      </span>
                      <span className="text-[11px] text-emerald-700 mt-1">
                        Net earnings payable
                      </span>
                    </div>
                  </div>

                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 pt-2 text-xs">
                    <div className="p-2.5 rounded-lg border border-[#bcc9c6]/30 bg-white">
                      <span className="text-[#565e74] block">Completed Payments</span>
                      <span className="text-sm font-bold text-[#141b2b]">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : summaryData?.successfully_completed_payments_count ??
                            0}
                      </span>
                    </div>
                    <div className="p-2.5 rounded-lg border border-[#bcc9c6]/30 bg-white">
                      <span className="text-[#565e74] block">Pending Payments</span>
                      <span className="text-sm font-bold text-amber-700">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : summaryData?.pending_payments_count ?? 0}
                      </span>
                    </div>
                    <div className="p-2.5 rounded-lg border border-[#bcc9c6]/30 bg-white">
                      <span className="text-[#565e74] block">Failed Payments</span>
                      <span className="text-sm font-bold text-red-600">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : summaryData?.failed_payments_count ?? 0}
                      </span>
                    </div>
                    <div className="p-2.5 rounded-lg border border-[#bcc9c6]/30 bg-white">
                      <span className="text-[#565e74] block">Refunded</span>
                      <span className="text-sm font-bold text-purple-700">
                        {paymentDisplay.status === "loading"
                          ? "—"
                          : summaryData?.payments_with_successful_refunds_count ??
                            0}
                      </span>
                    </div>
                  </div>

                  {Number(summaryData?.exceptional_captured_amount || 0) > 0 && (
                    <div className="p-3 rounded-lg bg-[#fff7ed] border border-[#fed7aa] text-xs text-[#9a3412] flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                      <span>
                        <strong className="font-semibold">
                          Exceptional Escrow Captures (Refund Required):
                        </strong>{" "}
                        {formatCurrency(
                          summaryData?.exceptional_captured_amount ?? 0
                        )}{" "}
                        · Refunded:{" "}
                        {formatCurrency(
                          summaryData?.exceptional_refunded_amount ?? 0
                        )}
                      </span>
                      <span className="text-[11px]">
                        Tracked separately from organizer-eligible revenue
                      </span>
                    </div>
                  )}
                </>
              )}
            </div>
          )}

          {/* Ticket Tiers Breakdown Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-4">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3 border-b border-[#bcc9c6]/40">
              <div className="flex flex-col gap-1">
                <div className="flex items-center gap-2.5 flex-wrap">
                  <h2 className="text-lg font-bold text-[#141b2b]">
                    Ticket Tiers & Inventory
                  </h2>

                  <span
                    className={`text-xs font-semibold px-2.5 py-0.5 rounded-full ${
                      isSeated
                        ? "bg-purple-50 text-purple-700 border border-purple-200"
                        : "bg-blue-50 text-blue-700 border border-blue-200"
                    }`}
                  >
                    {isSeated ? "Reserved Seating" : "General Admission"}
                  </span>
                </div>

                <p className="text-xs text-[#565e74]">
                  {ticketTypes.length}{" "}
                  {isSeated
                    ? `active seating ${ticketTypes.length === 1 ? "category" : "categories"}`
                    : `active ticket tier ${ticketTypes.length === 1 ? "configuration" : "configurations"}`}
                </p>
              </div>

              <span className="text-xs font-semibold px-2.5 py-1 rounded-full bg-[#00685f]/10 text-[#00685f]">
                {ticketCapacity.toLocaleString()} Total Capacity
              </span>
            </div>

            {/* Ticket Type / Seating Mode Banner */}
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 p-3 rounded-lg bg-[#f1f3ff] border border-[#bcc9c6]/40 text-xs">
              <div className="flex items-center gap-2">
                <span className="text-[#565e74] font-medium">Ticketing Type:</span>
                <span className="font-bold text-[#141b2b]">
                  {isSeated ? "Reserved Seating" : "General Admission"}
                </span>
              </div>

              <span className="text-[#565e74]">
                {isSeated
                  ? "Attendees select designated reserved seats from the configured layout below."
                  : "Open seating or standing admission with standard tier-based access."}
              </span>
            </div>

            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse">
                <thead>
                  <tr className="bg-[#f1f3ff] text-[11px] font-bold uppercase tracking-wider text-[#565e74]">
                    <th className="py-2.5 px-3 rounded-l-lg">
                      {isSeated ? "Category / Tier" : "Tier Name"}
                    </th>
                    <th className="py-2.5 px-3">Price</th>
                    <th className="py-2.5 px-3">Sold / Cap</th>
                    <th className="py-2.5 px-3 min-w-[120px]">Progress</th>
                    <th className="py-2.5 px-3 rounded-r-lg text-right">Status</th>
                  </tr>
                </thead>

                <tbody className="divide-y divide-[#bcc9c6]/30 text-xs sm:text-sm">
                  {ticketTypes.length === 0 ? (
                    <tr>
                      <td colSpan={5} className="py-6 text-center text-xs text-[#565e74]">
                        No ticket tiers configured.
                      </td>
                    </tr>
                  ) : (
                    ticketTypes.map((ticket, index) => {
                      const capacity = Number(ticket.TotalQuantity || 0);
                      const sold = Number(ticket.SoldQuantity || 0);
                      const tierPct =
                        capacity > 0 ? Math.round((sold / capacity) * 100) : 0;
                      const status = getTicketStatus(ticket);

                      return (
                        <tr key={ticket.ID || index} className="hover:bg-[#f9f9ff]">
                          <td className="py-3 px-3">
                            <div className="flex flex-col">
                              <span className="font-semibold text-[#141b2b]">
                                {ticket.Name}
                              </span>
                              {ticket.Description && ticket.Description !== ticket.Name && (
                                <span className="text-[11px] text-[#565e74] line-clamp-1">
                                  {ticket.Description}
                                </span>
                              )}
                            </div>
                          </td>

                          <td className="py-3 px-3 font-semibold text-[#141b2b] whitespace-nowrap">
                            ₹{Number(ticket.Price || 0).toLocaleString("en-IN")}
                          </td>

                          <td className="py-3 px-3 text-[#565e74] whitespace-nowrap">
                            {sold} / {capacity}
                          </td>

                          <td className="py-3 px-3 min-w-[120px]">
                            <div className="flex flex-col gap-1">
                              <div className="flex justify-between text-[11px] font-medium">
                                <span>{tierPct}%</span>
                              </div>
                              <ProgressBar pct={tierPct} />
                            </div>
                          </td>

                          <td className="py-3 px-3 text-right">
                            <span
                              className={`inline-block px-2.5 py-0.5 rounded-full text-[11px] font-medium ${
                                status === "Sold Out"
                                  ? "bg-red-50 text-red-600 border border-red-200"
                                  : status === "Selling Fast"
                                  ? "bg-amber-50 text-amber-700 border border-amber-200"
                                  : "bg-emerald-50 text-emerald-700 border border-emerald-200"
                              }`}
                            >
                              {status}
                            </span>
                          </td>
                        </tr>
                      );
                    })
                  )}
                </tbody>
              </table>
            </div>
          </div>

          {/* Configured Seat Layout Card (Only for SEATED events) */}
          {isSeated && layoutSections.length > 0 && (
            <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-6">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3 border-b border-[#bcc9c6]/40">
                <div className="flex flex-col gap-0.5">
                  <div className="flex items-center gap-2">
                    <h2 className="text-lg font-bold text-[#141b2b]">
                      Configured Seat Layout
                    </h2>
                    <span className="text-[11px] font-semibold px-2 py-0.5 rounded-full bg-purple-50 text-purple-700 border border-purple-200">
                      Reserved Seating
                    </span>
                  </div>
                  <p className="text-xs text-[#565e74]">
                    {seatLayout.LayoutName || seatLayout.layout_name || "Main Seating Layout"} •{" "}
                    {layoutColumns.length > 0 ? `${layoutColumns.length} Columns • ` : ""}
                    {layoutSections.length}{" "}
                    {layoutSections.length === 1 ? "Section" : "Sections"}
                  </p>
                </div>

                <div className="flex items-center gap-4 text-xs text-[#565e74] flex-wrap">
                  <div className="flex items-center gap-1.5">
                    <span className="size-3.5 rounded-md bg-white border border-[#00685f] inline-block shadow-2xs" />
                    <span>Available Seat</span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <span className="size-3.5 rounded-md bg-gray-100 border border-gray-300 inline-block line-through text-[8px] flex items-center justify-center text-gray-500 font-bold" />
                    <span>Disabled Seat</span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <span className="size-3.5 rounded-md border border-dashed border-[#bcc9c6] bg-gray-50 flex items-center justify-center text-[8px] text-[#8b95a5] font-bold">
                      —
                    </span>
                    <span>Gap / Spacer</span>
                  </div>
                </div>
              </div>

              {/* Stage / Front Indicator */}
              <div className="flex flex-col items-center">
                <div className="w-full max-w-lg py-2 px-6 rounded-t-xl bg-[#f1f3ff] border border-[#bcc9c6]/50 text-center shadow-2xs">
                  <span className="text-xs font-bold tracking-widest text-[#565e74] uppercase">
                    STAGE / FRONT OF VENUE
                  </span>
                </div>
                <div className="w-full max-w-lg h-1 bg-gradient-to-r from-transparent via-[#00685f]/40 to-transparent" />
              </div>

              {/* Sections Display */}
              <div className="flex flex-col gap-6">
                {layoutSections.map((section, sIdx) => {
                  const sectionRows = section.Rows || section.rows || [];
                  const sectionName = section.Name || section.name || "General";
                  const sectionPrice = section.Price ?? section.price ?? 0;
                  const sectionSeatCount = sectionRows.reduce((acc, r) => {
                    const seats = r.Seats || r.seats || [];
                    return (
                      acc +
                      seats.filter(
                        (s) =>
                          String(s.Status ?? s.status ?? "").toUpperCase() !== "GAP"
                      ).length
                    );
                  }, 0);

                  return (
                    <div
                      key={section.ID || section.id || sIdx}
                      className="bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-xl p-4 sm:p-5 flex flex-col gap-4 shadow-2xs"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2 pb-2.5 border-b border-[#bcc9c6]/30">
                        <div className="flex items-center gap-2">
                          <span className="size-3 rounded-full bg-[#00685f]" />
                          <h3 className="font-bold text-sm sm:text-base text-[#141b2b]">
                            {sectionName}
                          </h3>
                        </div>

                        <div className="flex items-center gap-3 text-xs">
                          <span className="font-semibold text-[#00685f]">
                            ₹{Number(sectionPrice).toLocaleString("en-IN")} / seat
                          </span>
                          <span className="text-[#565e74] bg-white px-2 py-0.5 rounded border border-[#bcc9c6]/40">
                            {sectionSeatCount} {sectionSeatCount === 1 ? "seat" : "seats"}
                          </span>
                        </div>
                      </div>

                      <div className="overflow-x-auto py-2">
                        <div className="flex flex-col gap-2.5 min-w-fit mx-auto items-center">
                          {/* Layout-wide Column Header Track */}
                          {layoutColumns.length > 0 && (
                            <div className="flex items-center gap-3 w-full justify-center pb-1 mb-1 border-b border-[#bcc9c6]/20">
                              <span className="w-12 text-right font-bold text-[10px] text-[#8b95a5] shrink-0 select-none">
                                COL
                              </span>
                              <div className="flex items-center gap-1.5 flex-nowrap justify-center">
                                {layoutColumns.map((col, cIdx) => (
                                  <div
                                    key={col.ID || col.id || cIdx}
                                    className="size-7 sm:size-8 flex items-center justify-center text-[10px] sm:text-xs font-bold text-[#4338ca] bg-[#eef2ff] border border-[#c7d2fe] rounded-md shrink-0 shadow-2xs select-none"
                                  >
                                    {col.Label ?? col.label ?? cIdx + 1}
                                  </div>
                                ))}
                              </div>
                              <span className="w-12 shrink-0 select-none" />
                            </div>
                          )}

                          {sectionRows.map((row, rIdx) => {
                            const rowName = row.RowName || row.row_name || "";
                            const rowSeats = row.Seats || row.seats || [];

                            return (
                              <div
                                key={row.ID || row.id || rIdx}
                                className="flex items-center gap-3 w-full justify-center"
                              >
                                <span className="w-12 text-right font-bold text-xs text-[#565e74] shrink-0 select-none">
                                  Row {rowName}
                                </span>

                                <div className="flex items-center gap-1.5 flex-nowrap justify-center">
                                  {layoutColumns.length > 0
                                    ? layoutColumns.map((col, colIdx) => {
                                        const seat = rowSeats.find((s) => {
                                          const colVal = s.GridCol ?? s.grid_col ?? s.gridCol;
                                          if (colVal !== undefined && colVal !== null) {
                                            return Number(colVal) === colIdx;
                                          }
                                          const seatColId = s.ColumnID ?? s.column_id ?? s.columnId;
                                          if (seatColId && (col.ID || col.id)) {
                                            return seatColId === (col.ID || col.id);
                                          }
                                          return false;
                                        });

                                        const seatStatus = String(
                                          seat?.Status ?? seat?.status ?? ""
                                        ).toUpperCase();
                                        const isGap = !seat || seatStatus === "GAP";

                                        if (isGap) {
                                          return (
                                            <div
                                              key={`gap-${row.ID || row.id || rIdx}-${col.ID || col.id || colIdx}`}
                                              className="size-7 sm:size-8 rounded-lg border border-dashed border-[#bcc9c6]/60 bg-gray-50/50 flex items-center justify-center text-[10px] sm:text-xs text-[#8b95a5]/40 select-none shrink-0"
                                              title={`Column ${col.Label ?? col.label ?? colIdx + 1} (Empty / Gap)`}
                                            >
                                              —
                                            </div>
                                          );
                                        }

                                        const isDisabled = seatStatus === "DISABLED";
                                        const seatNumber =
                                          seat.SeatNumber ??
                                          seat.seat_number ??
                                          seat.seatNumber ??
                                          colIdx + 1;

                                        return (
                                          <div
                                            key={seat.ID || seat.id || colIdx}
                                            title={`Row ${rowName}, Seat ${seatNumber}${
                                              isDisabled
                                                ? " (Disabled)"
                                                : ` - ₹${Number(sectionPrice).toLocaleString("en-IN")}`
                                            }`}
                                            className={`size-7 sm:size-8 rounded-lg flex items-center justify-center text-[10px] sm:text-xs font-semibold select-none transition-all shrink-0 ${
                                              isDisabled
                                                ? "bg-gray-100 text-gray-400 border border-gray-300 line-through opacity-60 cursor-not-allowed"
                                                : "bg-white text-[#141b2b] border border-[#bcc9c6] hover:border-[#00685f] hover:bg-[#00685f]/10 hover:text-[#00685f] shadow-2xs cursor-default"
                                            }`}
                                          >
                                            {seatNumber}
                                          </div>
                                        );
                                      })
                                    : rowSeats.map((seat, seatIdx) => {
                                        const isDisabled =
                                          String(seat.Status ?? seat.status ?? "").toUpperCase() === "DISABLED";
                                        const seatNumber =
                                          seat.SeatNumber ?? seat.seat_number ?? seat.seatNumber ?? seatIdx + 1;
                                        return (
                                          <div
                                            key={seat.ID || seat.id || seatIdx}
                                            title={`Row ${rowName}, Seat ${seatNumber}${
                                              isDisabled
                                                ? " (Disabled)"
                                                : ` - ₹${Number(sectionPrice).toLocaleString("en-IN")}`
                                            }`}
                                            className={`size-7 sm:size-8 rounded-lg flex items-center justify-center text-[10px] sm:text-xs font-semibold select-none transition-all shrink-0 ${
                                              isDisabled
                                                ? "bg-gray-100 text-gray-400 border border-gray-300 line-through opacity-60 cursor-not-allowed"
                                                : "bg-white text-[#141b2b] border border-[#bcc9c6] hover:border-[#00685f] hover:bg-[#00685f]/10 hover:text-[#00685f] shadow-2xs cursor-default"
                                            }`}
                                          >
                                            {seatNumber}
                                          </div>
                                        );
                                      })}
                                </div>

                                <span className="w-12 text-left font-bold text-xs text-[#565e74] shrink-0 select-none">
                                  Row {rowName}
                                </span>
                              </div>
                            );
                          })}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {/* Attendee Guidelines & Rules Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-4">
            <h2 className="text-lg font-bold text-[#141b2b] pb-2 border-b border-[#bcc9c6]/40">
              Attendee Guidelines & Instructions
            </h2>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs sm:text-sm">
              <div className="flex flex-col gap-1.5">
                <span className="font-semibold text-[#141b2b] uppercase tracking-wider text-[11px] text-[#565e74]">
                  Event Rules & Regulations
                </span>
                <p className="text-[#565e74] whitespace-pre-line leading-relaxed">
                  {eventData.Rules || "Standard venue rules apply."}
                </p>
              </div>

              <div className="flex flex-col gap-1.5">
                <span className="font-semibold text-[#141b2b] uppercase tracking-wider text-[11px] text-[#565e74]">
                  Arrival & Check-in Notes
                </span>
                <p className="text-[#565e74] whitespace-pre-line leading-relaxed">
                  {eventData.AttendeeInformation ||
                    "Check-in instructions will be delivered with ticket confirmation."}
                </p>
              </div>
            </div>
          </div>
        </div>

        {/* Right Column (4 cols): Schedule & Venue, Contact, Cancellation, and Extra Card */}
        <div className="lg:col-span-4 flex flex-col gap-6">
          {/* Schedule & Venue Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-4">
            <h3 className="text-base font-bold text-[#141b2b] pb-2 border-b border-[#bcc9c6]/40">
              Schedule & Location
            </h3>

            {/* Date & Time */}
            <div className="flex flex-col gap-2">
              <div className="flex items-start gap-3">
                <div className="size-8 rounded-lg bg-[#f1f3ff] flex items-center justify-center text-[#141b2b] shrink-0 mt-0.5">
                  <CalendarDetailIcon className="size-4" />
                </div>

                <div className="flex flex-col">
                  <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
                    Date & Timing
                  </span>
                  <span className="text-sm font-bold text-[#141b2b] mt-0.5">
                    {formatDate(schedule?.EventDate)}
                  </span>
                  <span className="text-xs text-[#565e74] flex items-center gap-1 mt-0.5">
                    <ClockIcon className="size-3 text-[#565e74]" />
                    <span>
                      {formatTimeRange()}
                      {calculateDuration() ? ` (${calculateDuration()})` : ""}
                    </span>
                  </span>
                </div>
              </div>
            </div>

            {/* Venue Details */}
            <div className="pt-3 border-t border-[#bcc9c6]/30 flex flex-col gap-2">
              <div className="flex items-start gap-3">
                <div className="size-8 rounded-lg bg-[#f1f3ff] flex items-center justify-center text-[#141b2b] shrink-0 mt-0.5">
                  <MapPinDetailIcon className="size-4" />
                </div>

                <div className="flex flex-col">
                  <span className="text-xs font-semibold text-[#565e74] uppercase tracking-wider">
                    Venue ({eventData.EventType || "PHYSICAL"})
                  </span>
                  <span className="text-sm font-bold text-[#141b2b] mt-0.5">
                    {venue?.Name ||
                      (eventData.EventType === "ONLINE"
                        ? "Online Event"
                        : "Venue configured")}
                  </span>

                  {venue?.Address && (
                    <span className="text-xs text-[#565e74] mt-0.5">
                      {venue.Address}
                    </span>
                  )}

                  {venue?.City && (
                    <span className="text-xs text-[#565e74]">
                      {venue.City}
                      {venue.State ? `, ${venue.State}` : ""}
                      {venue.PostalCode ? ` ${venue.PostalCode}` : ""}
                    </span>
                  )}

                  {venue?.Country && (
                    <span className="text-xs text-[#565e74]">
                      {venue.Country}
                    </span>
                  )}

                  {eventData.EventType === "ONLINE" && eventData.OnlineURL && (
                    <span className="text-xs text-[#00685f] mt-1 truncate">
                      Online link: {eventData.OnlineURL}
                    </span>
                  )}
                </div>
              </div>
            </div>
          </div>

          {/* Organizer Contact Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-3">
            <h3 className="text-base font-bold text-[#141b2b] pb-2 border-b border-[#bcc9c6]/40">
              Organizer Contact
            </h3>

            <div className="flex flex-col gap-2 text-xs sm:text-sm">
              <div className="flex justify-between py-1 border-b border-[#bcc9c6]/20">
                <span className="text-[#565e74]">Lead Organizer:</span>
                <span className="font-semibold text-[#141b2b]">
                  {contact?.Name || "N/A"}
                </span>
              </div>

              <div className="flex justify-between py-1 border-b border-[#bcc9c6]/20">
                <span className="text-[#565e74]">Phone:</span>
                <span className="font-semibold text-[#141b2b]">
                  {contact?.Phone || "N/A"}
                </span>
              </div>

              <div className="flex justify-between py-1">
                <span className="text-[#565e74]">Email:</span>
                <span className="font-semibold text-[#00685f] truncate max-w-[170px]">
                  {contact?.Email || "N/A"}
                </span>
              </div>
            </div>
          </div>

          {/* Cancellation Policy Card */}
          <div className="bg-white border border-[#bcc9c6] rounded-xl p-5 sm:p-6 shadow-2xs flex flex-col gap-3">
            <h3 className="text-base font-bold text-[#141b2b] pb-2 border-b border-[#bcc9c6]/40">
              Cancellation & Refund
            </h3>

            <div className="flex flex-col gap-2 text-xs sm:text-sm">
              <div className="flex justify-between py-1 border-b border-[#bcc9c6]/20">
                <span className="text-[#565e74]">Refund Policy:</span>
                <span className="font-semibold text-[#141b2b]">
                  {getRefundPolicyLabel()}
                </span>
              </div>

              <div className="flex justify-between py-1 border-b border-[#bcc9c6]/20">
                <span className="text-[#565e74]">Deadline:</span>
                <span className="font-semibold text-[#141b2b]">
                  {getCancellationDeadline()}
                </span>
              </div>

              {cancellation?.RefundPercentage !== undefined &&
                cancellation?.RefundPolicy === "PARTIAL" && (
                  <div className="flex justify-between py-1">
                    <span className="text-[#565e74]">Refund Percentage:</span>
                    <span className="font-semibold text-[#141b2b]">
                      {cancellation.RefundPercentage}%
                    </span>
                  </div>
                )}
            </div>
          </div>

          {/* Right Column Extra Slot (e.g. Pre-Publish Checklist or Event Management tools) */}
          {rightColumnExtra}
        </div>
      </div>
    </div>
  );
}
