import { useEffect, useMemo, useState } from "react";
import {
  exportOrganizerAttendeesReportCsv,
  exportOrganizerBookingsReportCsv,
  exportOrganizerEventsReportCsv,
  exportOrganizerRevenueReportCsv,
  getOrganizerAttendeesReport,
  getOrganizerBookingsReport,
  getOrganizerEventsReport,
  getOrganizerRevenueReport,
} from "../../api/organizerReportApi.js";
import { getOrganizerEvents } from "../../api/organizerApi.js";
import {
  ExportCsvButton,
  ReportFilterBar,
  ReportKpiCard,
  ReportPagination,
  ReportStateWrapper,
  ReportStatusBadge,
  ReportTabs,
} from "../../components/reports/ReportControls.jsx";
import {
  HorizontalMetricBars,
  StatusDistributionChart,
} from "../../components/reports/ReportCharts.jsx";
import { formatCurrency, formatDateTime } from "../../utils/formatters.js";
import {
  formatCount,
  formatOccupancy,
  getReportDateRange,
  normalizeEntityOptions,
  unwrapReportData,
} from "../../utils/reports.js";
import notify, { getErrorMessage } from "../../utils/toast.js";

const ORGANIZER_REPORT_TABS = [
  { id: "revenue", label: "Revenue" },
  { id: "events", label: "Event Performance" },
  { id: "bookings", label: "Bookings" },
  { id: "attendees", label: "Attendees & Check-In" },
];

const INITIAL_FILTERS = {
  search: "",
  startDate: "",
  endDate: "",
  eventId: "",
  paymentStatus: "",
  bookingStatus: "",
  checkInStatus: "",
  status: "",
  page: 1,
  limit: 10,
};

export default function OrganizerReportsPage() {
  const [activeTab, setActiveTab] = useState("revenue");
  const [activePreset, setActivePreset] = useState("ALL");
  const [filters, setFilters] = useState(INITIAL_FILTERS);
  const [debouncedSearch, setDebouncedSearch] = useState("");

  const [reportData, setReportData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState(false);
  const [refreshNonce, setRefreshNonce] = useState(0);

  const [eventOptions, setEventOptions] = useState([]);

  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedSearch(filters.search.trim());
    }, 300);
    return () => clearTimeout(timer);
  }, [filters.search]);

  useEffect(() => {
    let cancelled = false;
    async function loadMyEvents() {
      try {
        const res = await getOrganizerEvents({ limit: 100 });
        if (cancelled) return;
        setEventOptions(
          normalizeEntityOptions(
            res,
            "events",
            ["id", "ID", "event_id"],
            ["title", "Title", "name"],
            "Untitled Event"
          )
        );
      } catch {
        if (!cancelled) setEventOptions([]);
      }
    }
    loadMyEvents();
    return () => {
      cancelled = true;
    };
  }, []);

  const effectiveQuery = useMemo(
    () => ({
      ...filters,
      search: debouncedSearch,
    }),
    [filters, debouncedSearch]
  );

  useEffect(() => {
    let cancelled = false;

    async function fetchOrganizerReport() {
      if (
        activeTab !== "attendees" &&
        effectiveQuery.startDate &&
        effectiveQuery.endDate &&
        effectiveQuery.startDate > effectiveQuery.endDate
      ) {
        setError("End date must be on or after the start date.");
        setLoading(false);
        return;
      }

      setLoading(true);
      setError("");
      try {
        let response;
        switch (activeTab) {
          case "events":
            response = await getOrganizerEventsReport(effectiveQuery);
            break;
          case "bookings":
            response = await getOrganizerBookingsReport(effectiveQuery);
            break;
          case "attendees":
            response = await getOrganizerAttendeesReport(effectiveQuery);
            break;
          case "revenue":
          default:
            response = await getOrganizerRevenueReport(effectiveQuery);
            break;
        }
        if (!cancelled) {
          setReportData(unwrapReportData(response));
        }
      } catch (err) {
        if (!cancelled) {
          setError(getErrorMessage(err, "Unable to load organizer report."));
        }
      } finally {
        if (!cancelled) {
          setLoading(false);
        }
      }
    }

    fetchOrganizerReport();
    return () => {
      cancelled = true;
    };
  }, [activeTab, effectiveQuery, refreshNonce]);

  const handleTabChange = (nextTab) => {
    setActiveTab(nextTab);
    setFilters((prev) => ({ ...prev, page: 1 }));
  };

  const handleSelectPreset = (presetId) => {
    setActivePreset(presetId);
    const range = getReportDateRange(presetId);
    setFilters((prev) => ({
      ...prev,
      startDate: range.startDate,
      endDate: range.endDate,
      page: 1,
    }));
  };

  const handleFilterChange = (key, value, isCustomDate = false) => {
    if (isCustomDate) {
      setActivePreset("CUSTOM");
    }
    setFilters((prev) => ({ ...prev, [key]: value, page: 1 }));
  };

  const handleReset = () => {
    setActivePreset("ALL");
    setFilters(INITIAL_FILTERS);
  };

  const handleExportCsv = async () => {
    if (
      activeTab !== "attendees" &&
      effectiveQuery.startDate &&
      effectiveQuery.endDate &&
      effectiveQuery.startDate > effectiveQuery.endDate
    ) {
      notify.error("End date must be on or after the start date.");
      return;
    }

    setExporting(true);
    try {
      let result;
      switch (activeTab) {
        case "events":
          result = await exportOrganizerEventsReportCsv(effectiveQuery);
          break;
        case "bookings":
          result = await exportOrganizerBookingsReportCsv(effectiveQuery);
          break;
        case "attendees":
          result = await exportOrganizerAttendeesReportCsv(effectiveQuery);
          break;
        case "revenue":
        default:
          result = await exportOrganizerRevenueReportCsv(effectiveQuery);
          break;
      }
      notify.success(`Exported ${result.filename}`);
    } catch (err) {
      notify.error(err, { fallback: "Failed to export CSV report." });
    } finally {
      setExporting(false);
    }
  };

  const selectControls = useMemo(() => {
    const base = [
      {
        key: "eventId",
        label: "Event",
        options: [{ value: "", label: "All My Events" }, ...eventOptions],
      },
    ];

    if (activeTab === "revenue") {
      base.push({
        key: "paymentStatus",
        label: "Payment Status",
        options: [
          { value: "", label: "All Statuses" },
          { value: "SUCCESS", label: "Success" },
          { value: "PENDING", label: "Pending" },
          { value: "FAILED", label: "Failed" },
          { value: "REFUNDED", label: "Refunded" },
        ],
      });
    } else if (activeTab === "events") {
      base.push({
        key: "status",
        label: "Event Status",
        options: [
          { value: "", label: "All Events" },
          { value: "UPCOMING", label: "Upcoming" },
          { value: "ONGOING", label: "Ongoing" },
          { value: "COMPLETED", label: "Completed" },
          { value: "CANCELLED", label: "Cancelled" },
          { value: "DRAFT", label: "Draft" },
          { value: "PUBLISHED", label: "Published" },
        ],
      });
    } else if (activeTab === "bookings") {
      base.push(
        {
          key: "bookingStatus",
          label: "Booking Status",
          options: [
            { value: "", label: "All Bookings" },
            { value: "CONFIRMED", label: "Confirmed" },
            { value: "PARTIALLY_CANCELLED", label: "Partially Cancelled" },
            { value: "CANCELLED", label: "Cancelled" },
            { value: "PENDING", label: "Pending" },
          ],
        },
        {
          key: "paymentStatus",
          label: "Payment Status",
          options: [
            { value: "", label: "All Payments" },
            { value: "SUCCESS", label: "Success" },
            { value: "PENDING", label: "Pending" },
            { value: "FAILED", label: "Failed" },
            { value: "REFUNDED", label: "Refunded" },
            { value: "FULL", label: "Fully Refunded" },
            { value: "PARTIAL", label: "Partially Refunded" },
            { value: "PENDING_REFUND", label: "Pending Refund" },
          ],
        }
      );
    } else if (activeTab === "attendees") {
      base.push({
        key: "checkInStatus",
        label: "Check-In Status",
        options: [
          { value: "", label: "All Admissions" },
          { value: "USED", label: "Checked In" },
          { value: "VALID", label: "Not Checked In" },
          { value: "CANCELLED_REFUNDED", label: "Cancelled / Refunded" },
        ],
      });
    }
    return base;
  }, [activeTab, eventOptions]);

  const rows = useMemo(() => {
    if (!reportData) return [];
    if (activeTab === "revenue") return reportData.transactions || [];
    if (activeTab === "events") return reportData.events || [];
    if (activeTab === "bookings") return reportData.bookings || [];
    if (activeTab === "attendees") return reportData.attendees || [];
    return [];
  }, [activeTab, reportData]);

  const summary = reportData?.summary || {};
  const eventBreakdown = reportData?.event_breakdown || [];
  const totalRecords = Number(reportData?.total_records || 0);
  const totalPages = Number(reportData?.total_pages || 1);

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-[#141b2b] tracking-tight">
            Organizer Reports
          </h1>
          <p className="text-sm text-slate-500 mt-1">
            Track revenue, event occupancy, bookings, and attendee check-ins across your events.
          </p>
        </div>
        <ExportCsvButton exporting={exporting} onClick={handleExportCsv} />
      </div>

      <ReportTabs tabs={ORGANIZER_REPORT_TABS} activeTab={activeTab} onChange={handleTabChange} />

      <ReportFilterBar
        filters={filters}
        activePreset={activePreset}
        onSelectPreset={handleSelectPreset}
        onFilterChange={handleFilterChange}
        onReset={handleReset}
        showDateRange={activeTab !== "attendees"}
        selectControls={selectControls}
        searchPlaceholder={
          activeTab === "attendees"
            ? "Search ticket code, booking ref, attendee name/email..."
            : activeTab === "events"
            ? "Search event title, category, city..."
            : "Search booking ref, event title, customer..."
        }
      />

      {activeTab === "revenue" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
            <ReportKpiCard
              label="Gross Captured"
              value={formatCurrency(summary.gross_captured_amount || 0)}
              subtitle={`${formatCount(summary.successful_transactions)} captured transactions`}
              tone="emerald"
            />
            <ReportKpiCard
              label="Organizer Earnings"
              value={formatCurrency(summary.organizer_earnings || 0)}
              subtitle="Net organizer allocation"
              tone="indigo"
            />
            <ReportKpiCard
              label="Platform Fees"
              value={formatCurrency(summary.platform_fees || 0)}
              subtitle="Service fees (net of refunds)"
            />
            <ReportKpiCard
              label="Refunded"
              value={formatCurrency(summary.total_refunded_amount || 0)}
              subtitle="Completed refunds"
              tone="rose"
            />
            <ReportKpiCard
              label="Net Captured"
              value={formatCurrency(summary.net_captured_amount || 0)}
              subtitle="Gross captured minus refunds"
            />
          </div>

          {summary.settled_amount !== undefined && (
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
              <ReportKpiCard
                label="Settled Payouts"
                value={formatCurrency(summary.settled_amount)}
                subtitle="Live completed payout total"
                tone="emerald"
              />
              <ReportKpiCard
                label="In-Flight Settlement Hold"
                value={formatCurrency(summary.pending_settlement_amount)}
                subtitle="Pending / approved payout requests"
                tone="amber"
              />
              <ReportKpiCard
                label="Available for Settlement"
                value={formatCurrency(summary.available_settlement_balance)}
                subtitle="Eligible net payout balance"
                tone="indigo"
              />
            </div>
          )}

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <StatusDistributionChart
              title="Transaction Breakdown"
              subtitle="Payment attempts matching your active filters"
              segments={[
                { label: "Success", count: summary.successful_transactions, hex: "#00685f" },
                { label: "Pending", count: summary.pending_transactions, hex: "#d97706" },
                { label: "Failed", count: summary.failed_transactions, hex: "#e11d48" },
                {
                  label: "Refund Required",
                  count: summary.refund_required_transactions,
                  hex: "#4648d4",
                },
              ]}
            />
            <HorizontalMetricBars
              title="Recent Transaction Amounts"
              subtitle="Captured gross amount on current page"
              items={rows.slice(0, 6).map((item) => ({
                label: `${item.booking_number || item.payment_id} · ${item.event_title || "Event"}`,
                value: item.amount,
              }))}
              valueFormatter={(v) => formatCurrency(v)}
            />
          </div>
        </>
      )}

      {activeTab === "events" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
            <ReportKpiCard
              label="Total Events"
              value={formatCount(summary.total_events)}
              subtitle={`${formatCount(summary.upcoming_events)} upcoming · ${formatCount(
                summary.completed_events
              )} completed`}
            />
            <ReportKpiCard
              label="Tickets Sold"
              value={formatCount(summary.total_tickets_sold)}
              subtitle={`${formatCount(summary.total_checked_in)} checked in`}
              tone="emerald"
            />
            <ReportKpiCard
              label="Average Occupancy"
              value={formatOccupancy(summary.average_occupancy_rate)}
              subtitle={`Capacity ${formatCount(summary.total_capacity)}`}
              tone="indigo"
            />
            <ReportKpiCard
              label="Gross Revenue"
              value={formatCurrency(summary.gross_revenue || 0)}
              subtitle={`${formatCurrency(summary.total_refunds || 0)} refunded`}
            />
            <ReportKpiCard
              label="Your Earnings"
              value={formatCurrency(summary.organizer_earnings || 0)}
              subtitle={`Net revenue ${formatCurrency(summary.net_revenue || 0)}`}
            />
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <HorizontalMetricBars
              title="Earnings by Event"
              subtitle="Organizer earnings on current page"
              items={rows.slice(0, 6).map((evt) => ({
                label: evt.title,
                value: evt.organizer_earnings,
                meta: `${formatCount(evt.tickets_sold)}/${formatCount(evt.capacity)}`,
              }))}
              valueFormatter={(v) => formatCurrency(v)}
            />
            <StatusDistributionChart
              title="Your Event Lifecycle"
              subtitle="Count by event status"
              segments={[
                { label: "Upcoming", count: summary.upcoming_events, hex: "#00685f" },
                { label: "Ongoing", count: summary.ongoing_events, hex: "#4648d4" },
                { label: "Completed", count: summary.completed_events, hex: "#0f766e" },
                { label: "Draft", count: summary.draft_events, hex: "#d97706" },
                { label: "Cancelled", count: summary.cancelled_events, hex: "#e11d48" },
              ]}
            />
          </div>
        </>
      )}

      {activeTab === "bookings" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <ReportKpiCard
              label="Total Bookings"
              value={formatCount(summary.total_bookings)}
              subtitle={`${formatCount(summary.total_tickets_sold)} active tickets`}
              tone="emerald"
            />
            <ReportKpiCard
              label="Confirmed / Partial"
              value={`${formatCount(summary.confirmed_bookings)} / ${formatCount(
                summary.partially_cancelled_bookings
              )}`}
              subtitle={`${formatCount(summary.cancelled_bookings)} cancelled`}
              tone="indigo"
            />
            <ReportKpiCard
              label="Gross Captured"
              value={formatCurrency(summary.gross_captured_amount || 0)}
              subtitle={`${formatCurrency(summary.total_refunded_amount || 0)} refunded`}
            />
            <ReportKpiCard
              label="Net Captured"
              value={formatCurrency(summary.net_captured_amount || 0)}
              subtitle="Captured minus gateway refunds"
            />
          </div>

          <StatusDistributionChart
            title="Booking Status Summary"
            subtitle="Order volume matching active filters"
            segments={[
              { label: "Confirmed", count: summary.confirmed_bookings, hex: "#00685f" },
              {
                label: "Partially Cancelled",
                count: summary.partially_cancelled_bookings,
                hex: "#4648d4",
              },
              { label: "Cancelled", count: summary.cancelled_bookings, hex: "#e11d48" },
            ]}
          />
        </>
      )}

      {activeTab === "attendees" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
            <ReportKpiCard
              label="Issued Passes"
              value={formatCount(summary.total_issued_tickets)}
              subtitle={`${formatCount(summary.active_eligible_admissions)} eligible`}
            />
            <ReportKpiCard
              label="Checked In"
              value={formatCount(summary.checked_in_tickets)}
              subtitle="Admitted at gate"
              tone="emerald"
            />
            <ReportKpiCard
              label="Pending Check-In"
              value={formatCount(summary.pending_check_in_tickets)}
              subtitle="Valid passes awaiting scan"
              tone="amber"
            />
            <ReportKpiCard
              label="Cancelled / Void"
              value={formatCount(summary.cancelled_tickets)}
              subtitle="Cancelled or refunded passes"
              tone="rose"
            />
            <ReportKpiCard
              label="Check-In Rate"
              value={formatOccupancy(summary.check_in_rate)}
              subtitle="Checked-in / eligible"
              tone="indigo"
            />
          </div>

          {eventBreakdown.length > 0 && (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              <HorizontalMetricBars
                title="Event Check-In Rate (%)"
                subtitle="Share of eligible attendees checked in per event"
                items={eventBreakdown.slice(0, 6).map((eb) => ({
                  label: eb.event_title,
                  value: eb.check_in_rate,
                  meta: `${formatCount(eb.checked_in_count)}/${formatCount(eb.total_attendees)}`,
                }))}
                valueFormatter={(v) => formatOccupancy(v)}
              />
              <div className="bg-white border border-slate-200 rounded-xl p-5 shadow-xs overflow-x-auto">
                <h3 className="text-sm font-semibold text-[#141b2b] mb-3">
                  Event Check-In Summary
                </h3>
                <table className="min-w-full divide-y divide-slate-200 text-xs">
                  <thead className="bg-slate-50 text-left font-semibold text-slate-600 uppercase">
                    <tr>
                      <th className="px-3 py-2">Event</th>
                      <th className="px-3 py-2 text-right">Checked In</th>
                      <th className="px-3 py-2 text-right">Pending</th>
                      <th className="px-3 py-2 text-right">Cancelled</th>
                      <th className="px-3 py-2 text-right">Rate</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100">
                    {eventBreakdown.slice(0, 6).map((eb) => (
                      <tr key={eb.event_id}>
                        <td className="px-3 py-2 font-medium text-[#141b2b]">{eb.event_title}</td>
                        <td className="px-3 py-2 text-right tabular-nums text-[#00685f] font-semibold">
                          {formatCount(eb.checked_in_count)}
                        </td>
                        <td className="px-3 py-2 text-right tabular-nums text-amber-700">
                          {formatCount(eb.not_checked_in_count)}
                        </td>
                        <td className="px-3 py-2 text-right tabular-nums text-rose-600">
                          {formatCount(eb.cancelled_count)}
                        </td>
                        <td className="px-3 py-2 text-right tabular-nums font-semibold">
                          {formatOccupancy(eb.check_in_rate)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}

      <ReportStateWrapper
        loading={loading}
        error={error}
        isEmpty={rows.length === 0}
        onRetry={() => setRefreshNonce((n) => n + 1)}
      >
        <div className="bg-white border border-slate-200 rounded-xl shadow-xs overflow-hidden">
          <div className="overflow-x-auto">
            {activeTab === "revenue" && (
              <table className="min-w-full divide-y divide-slate-200 text-sm">
                <thead className="bg-slate-50 text-left text-xs font-semibold text-slate-600 uppercase tracking-wider">
                  <tr>
                    <th className="px-4 py-3">Booking Ref</th>
                    <th className="px-4 py-3">Event</th>
                    <th className="px-4 py-3">Customer</th>
                    <th className="px-4 py-3 text-right">Gross</th>
                    <th className="px-4 py-3 text-right">Platform Fee</th>
                    <th className="px-4 py-3 text-right">Your Earnings</th>
                    <th className="px-4 py-3 text-right">Refunded</th>
                    <th className="px-4 py-3">Status</th>
                    <th className="px-4 py-3">Paid / Created</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.payment_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        {item.booking_number || item.payment_id.slice(0, 8)}
                      </td>
                      <td className="px-4 py-3 font-medium text-[#141b2b]">
                        {item.event_title || "—"}
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer_email || ""}</div>
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#141b2b]">
                        {formatCurrency(item.amount)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-600">
                        {formatCurrency(item.platform_fee)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#00685f]">
                        {formatCurrency(item.organizer_earnings)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-rose-600">
                        {formatCurrency(item.refunded_amount)}
                      </td>
                      <td className="px-4 py-3">
                        <ReportStatusBadge status={item.status} />
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-500 whitespace-nowrap">
                        {formatDateTime(item.paid_at || item.created_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}

            {activeTab === "events" && (
              <table className="min-w-full divide-y divide-slate-200 text-sm">
                <thead className="bg-slate-50 text-left text-xs font-semibold text-slate-600 uppercase tracking-wider">
                  <tr>
                    <th className="px-4 py-3">Event</th>
                    <th className="px-4 py-3">Category / City</th>
                    <th className="px-4 py-3">Lifecycle</th>
                    <th className="px-4 py-3 text-right">Sold / Cap</th>
                    <th className="px-4 py-3 text-right">Checked-In</th>
                    <th className="px-4 py-3 text-right">Occupancy</th>
                    <th className="px-4 py-3 text-right">Gross</th>
                    <th className="px-4 py-3 text-right">Earnings</th>
                    <th className="px-4 py-3 text-right">Refunds</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.event_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-medium text-[#141b2b]">{item.title}</td>
                      <td className="px-4 py-3 text-xs text-slate-600">
                        <div>{item.category_name || "—"}</div>
                        <div className="text-slate-400">
                          {item.city || item.event_type || "—"}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <ReportStatusBadge status={item.lifecycle_status || item.publication_status} />
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-700">
                        {formatCount(item.tickets_sold)} / {formatCount(item.capacity)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-600">
                        {formatCount(item.checked_in_count)}
                      </td>
                      <td className="px-4 py-3 text-right font-medium tabular-nums">
                        {formatOccupancy(item.occupancy_rate)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-700">
                        {formatCurrency(item.gross_revenue)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#00685f]">
                        {formatCurrency(item.organizer_earnings)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-rose-600">
                        {formatCurrency(item.total_refunds)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}

            {activeTab === "bookings" && (
              <table className="min-w-full divide-y divide-slate-200 text-sm">
                <thead className="bg-slate-50 text-left text-xs font-semibold text-slate-600 uppercase tracking-wider">
                  <tr>
                    <th className="px-4 py-3">Booking Ref</th>
                    <th className="px-4 py-3">Customer</th>
                    <th className="px-4 py-3">Event</th>
                    <th className="px-4 py-3 text-right">Tickets</th>
                    <th className="px-4 py-3 text-right">Order Total</th>
                    <th className="px-4 py-3">Booking Status</th>
                    <th className="px-4 py-3">Payment / Refund</th>
                    <th className="px-4 py-3">Created</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        {item.booking_number}
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer?.full_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer?.email || ""}</div>
                      </td>
                      <td className="px-4 py-3 font-medium text-[#141b2b]">
                        {item.event?.title || "—"}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-700">
                        {item.ticket_count}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#141b2b]">
                        {formatCurrency(item.original_booking_total)}
                      </td>
                      <td className="px-4 py-3">
                        <ReportStatusBadge status={item.booking_status} />
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          <ReportStatusBadge status={item.payment_status} />
                          {item.refund_status && <ReportStatusBadge status={item.refund_status} />}
                        </div>
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-500 whitespace-nowrap">
                        {formatDateTime(item.created_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}

            {activeTab === "attendees" && (
              <table className="min-w-full divide-y divide-slate-200 text-sm">
                <thead className="bg-slate-50 text-left text-xs font-semibold text-slate-600 uppercase tracking-wider">
                  <tr>
                    <th className="px-4 py-3">Ticket Code</th>
                    <th className="px-4 py-3">Attendee</th>
                    <th className="px-4 py-3">Event</th>
                    <th className="px-4 py-3">Tier / Seat</th>
                    <th className="px-4 py-3 text-right">Price</th>
                    <th className="px-4 py-3">Check-In Status</th>
                    <th className="px-4 py-3">Checked-In At</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.ticket_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        <div>{item.ticket_code}</div>
                        <div className="text-[11px] font-normal text-slate-400">
                          {item.booking_number}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer?.full_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer?.email || ""}</div>
                      </td>
                      <td className="px-4 py-3 font-medium text-[#141b2b]">
                        {item.event?.title || "—"}
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-600">
                        <div>{item.ticket_type_name || "General"}</div>
                        <div className="text-slate-400">
                          {item.seat_label ||
                            (item.admission_number ? `Admission #${item.admission_number}` : "—")}
                        </div>
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-[#141b2b]">
                        {formatCurrency(item.price)}
                      </td>
                      <td className="px-4 py-3">
                        <ReportStatusBadge status={item.status} />
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-500 whitespace-nowrap">
                        {item.used_at ? formatDateTime(item.used_at) : "—"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>

          <ReportPagination
            page={filters.page}
            limit={filters.limit}
            totalRecords={totalRecords}
            totalPages={totalPages}
            onPageChange={(nextPage) => setFilters((prev) => ({ ...prev, page: nextPage }))}
            onLimitChange={(nextLimit) =>
              setFilters((prev) => ({ ...prev, limit: nextLimit, page: 1 }))
            }
          />
        </div>
      </ReportStateWrapper>
    </div>
  );
}
