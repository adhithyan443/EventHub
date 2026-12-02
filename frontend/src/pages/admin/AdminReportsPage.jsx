import { useEffect, useMemo, useState } from "react";
import {
  exportAdminBookingsReportCsv,
  exportAdminEventsReportCsv,
  exportAdminRefundsReportCsv,
  exportAdminRevenueReportCsv,
  getAdminBookingsReport,
  getAdminEventsReport,
  getAdminRefundsReport,
  getAdminRevenueReport,
} from "../../api/adminReportApi.js";
import { getOrganizers } from "../../api/adminOrganizerApi.js";
import { getAdminEvents } from "../../api/adminEventApi.js";
import { getAdminCategories } from "../../api/adminCategoryApi.js";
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
  toNumber,
  unwrapReportData,
} from "../../utils/reports.js";
import notify, { getErrorMessage } from "../../utils/toast.js";

const ADMIN_REPORT_TABS = [
  { id: "revenue", label: "Revenue" },
  { id: "bookings", label: "Bookings" },
  { id: "refunds", label: "Refunds" },
  { id: "events", label: "Event Performance" },
];

const INITIAL_FILTERS = {
  search: "",
  startDate: "",
  endDate: "",
  organizerId: "",
  eventId: "",
  paymentStatus: "",
  bookingStatus: "",
  refundStatus: "",
  category: "",
  city: "",
  status: "",
  page: 1,
  limit: 10,
};

export default function AdminReportsPage() {
  const [activeTab, setActiveTab] = useState("revenue");
  const [activePreset, setActivePreset] = useState("ALL");
  const [filters, setFilters] = useState(INITIAL_FILTERS);
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const [debouncedCity, setDebouncedCity] = useState("");

  const [reportData, setReportData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState(false);
  const [refreshNonce, setRefreshNonce] = useState(0);

  const [organizerOptions, setOrganizerOptions] = useState([]);
  const [eventOptions, setEventOptions] = useState([]);
  const [categoryOptions, setCategoryOptions] = useState([]);

  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedSearch(filters.search.trim());
    }, 300);
    return () => clearTimeout(timer);
  }, [filters.search]);

  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedCity(filters.city.trim());
    }, 300);
    return () => clearTimeout(timer);
  }, [filters.city]);

  useEffect(() => {
    let cancelled = false;
    async function loadLookups() {
      try {
        const [orgRes, catRes] = await Promise.allSettled([
          getOrganizers({ limit: 100 }),
          getAdminCategories({ limit: 100 }),
        ]);
        if (cancelled) return;
        if (orgRes.status === "fulfilled") {
          setOrganizerOptions(
            normalizeEntityOptions(
              orgRes.value,
              "organizers",
              ["id", "ID", "organizer_id"],
              ["business_name", "BusinessName", "user_name", "name"],
              "Unnamed Organizer"
            )
          );
        }
        if (catRes.status === "fulfilled") {
          setCategoryOptions(
            normalizeEntityOptions(
              catRes.value,
              "categories",
              ["name", "Name"],
              ["name", "Name"],
              "Category"
            )
          );
        }
      } catch {
        // Non-blocking lookup failure
      }
    }
    loadLookups();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    async function loadEvents() {
      try {
        const res = await getAdminEvents({
          limit: 100,
          organizerId: filters.organizerId || "",
        });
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
    loadEvents();
    return () => {
      cancelled = true;
    };
  }, [filters.organizerId]);

  const effectiveQuery = useMemo(
    () => ({
      ...filters,
      search: debouncedSearch,
      city: debouncedCity,
    }),
    [filters, debouncedSearch, debouncedCity]
  );

  useEffect(() => {
    let cancelled = false;

    async function fetchAdminReport() {
      if (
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
          case "bookings":
            response = await getAdminBookingsReport(effectiveQuery);
            break;
          case "refunds":
            response = await getAdminRefundsReport(effectiveQuery);
            break;
          case "events":
            response = await getAdminEventsReport(effectiveQuery);
            break;
          case "revenue":
          default:
            response = await getAdminRevenueReport(effectiveQuery);
            break;
        }
        if (!cancelled) {
          setReportData(unwrapReportData(response));
        }
      } catch (err) {
        if (!cancelled) {
          setError(getErrorMessage(err, "Unable to load admin report data."));
        }
      } finally {
        if (!cancelled) {
          setLoading(false);
        }
      }
    }

    fetchAdminReport();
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
    setFilters((prev) => {
      const next = { ...prev, [key]: value, page: 1 };
      if (key === "organizerId") {
        next.eventId = "";
      }
      return next;
    });
  };

  const handleReset = () => {
    setActivePreset("ALL");
    setFilters(INITIAL_FILTERS);
  };

  const handleExportCsv = async () => {
    if (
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
        case "bookings":
          result = await exportAdminBookingsReportCsv(effectiveQuery);
          break;
        case "refunds":
          result = await exportAdminRefundsReportCsv(effectiveQuery);
          break;
        case "events":
          result = await exportAdminEventsReportCsv(effectiveQuery);
          break;
        case "revenue":
        default:
          result = await exportAdminRevenueReportCsv(effectiveQuery);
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
        key: "organizerId",
        label: "Organizer",
        options: [{ value: "", label: "All Organizers" }, ...organizerOptions],
      },
      {
        key: "eventId",
        label: "Event",
        options: [{ value: "", label: "All Events" }, ...eventOptions],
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
          { value: "REFUND_REQUIRED", label: "Refund Required" },
          { value: "REFUNDED", label: "Refunded" },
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
            { value: "EXPIRED", label: "Expired" },
            { value: "FAILED", label: "Failed" },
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
    } else if (activeTab === "refunds") {
      base.push({
        key: "refundStatus",
        label: "Refund Status",
        options: [
          { value: "", label: "All Refund Statuses" },
          { value: "SUCCESS", label: "Completed / Success" },
          { value: "PENDING", label: "Pending" },
          { value: "PROCESSING", label: "Processing" },
          { value: "FAILED", label: "Failed" },
        ],
      });
    } else if (activeTab === "events") {
      base.push(
        {
          key: "category",
          label: "Category",
          options: [{ value: "", label: "All Categories" }, ...categoryOptions],
        },
        {
          key: "status",
          label: "Lifecycle / Status",
          options: [
            { value: "", label: "All Events" },
            { value: "UPCOMING", label: "Upcoming" },
            { value: "ONGOING", label: "Ongoing" },
            { value: "COMPLETED", label: "Completed" },
            { value: "CANCELLED", label: "Cancelled" },
            { value: "DRAFT", label: "Draft" },
            { value: "PUBLISHED", label: "Published" },
          ],
        }
      );
    }
    return base;
  }, [activeTab, organizerOptions, eventOptions, categoryOptions]);

  const extraInputs = useMemo(() => {
    if (activeTab !== "events") return [];
    return [{ key: "city", label: "City", placeholder: "e.g. Bengaluru" }];
  }, [activeTab]);

  const rows = useMemo(() => {
    if (!reportData) return [];
    if (activeTab === "revenue") return reportData.transactions || [];
    if (activeTab === "bookings") return reportData.bookings || [];
    if (activeTab === "refunds") return reportData.refunds || [];
    if (activeTab === "events") return reportData.events || [];
    return [];
  }, [activeTab, reportData]);

  const summary = reportData?.summary || {};
  const totalRecords = Number(reportData?.total_records || 0);
  const totalPages = Number(reportData?.total_pages || 1);

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-[#141b2b] tracking-tight">
            Platform Reports
          </h1>
          <p className="text-sm text-slate-500 mt-1">
            Audit platform revenue, bookings, refunds, and event performance with live CSV exports.
          </p>
        </div>
        <ExportCsvButton exporting={exporting} onClick={handleExportCsv} />
      </div>

      <ReportTabs tabs={ADMIN_REPORT_TABS} activeTab={activeTab} onChange={handleTabChange} />

      <ReportFilterBar
        filters={filters}
        activePreset={activePreset}
        onSelectPreset={handleSelectPreset}
        onFilterChange={handleFilterChange}
        onReset={handleReset}
        selectControls={selectControls}
        extraInputs={extraInputs}
        searchPlaceholder={
          activeTab === "events"
            ? "Search event title, organizer, city..."
            : activeTab === "refunds"
            ? "Search booking ref, gateway refund ID, customer..."
            : "Search booking ref, payment ID, event, customer..."
        }
      />

      {activeTab === "revenue" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6 gap-4">
            <ReportKpiCard
              label="Gross Captured"
              value={formatCurrency(summary.gross_captured_amount || 0)}
              subtitle={`${formatCount(summary.successful_transactions)} captured payments`}
              tone="emerald"
            />
            <ReportKpiCard
              label="Total Refunded"
              value={formatCurrency(summary.total_refunded_amount || 0)}
              subtitle="Completed gateway refunds"
              tone="rose"
            />
            <ReportKpiCard
              label="Net Collections"
              value={formatCurrency(summary.net_collections || 0)}
              subtitle="Captured minus refunds"
              tone="indigo"
            />
            <ReportKpiCard
              label="Platform Fees"
              value={formatCurrency(summary.platform_fee_revenue || 0)}
              subtitle="Commission earnings (net of refunds)"
            />
            <ReportKpiCard
              label="Tax Liability"
              value={formatCurrency(summary.tax_liability || 0)}
              subtitle="GST collected (net of refunds)"
            />
            <ReportKpiCard
              label="Organizer Earnings"
              value={formatCurrency(summary.organizer_earnings || 0)}
              subtitle={
                summary.unallocated_captured_count > 0
                  ? `${formatCount(summary.unallocated_captured_count)} unallocated captures`
                  : "All captured payments allocated"
              }
              tone={summary.unallocated_captured_count > 0 ? "amber" : "default"}
            />
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <StatusDistributionChart
              title="Transaction Lifecycle Mix"
              subtitle="Count of payment attempts matching current filters"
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
              title="Top Transactions on Page"
              subtitle="Gross amount across visible payment rows"
              items={rows.slice(0, 6).map((item) => ({
                label: `${item.booking_number || item.payment_id} · ${item.event_title || "Event"}`,
                value: item.amount,
                meta: item.organizer_name ? `(${item.organizer_name})` : "",
              }))}
              valueFormatter={(v) => formatCurrency(v)}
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
              subtitle={`${formatCount(summary.total_tickets_sold)} active tickets sold`}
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
              subtitle="Authoritative captured net of refunds"
            />
          </div>

          <StatusDistributionChart
            title="Booking Status Breakdown"
            subtitle="Order volume by current booking status"
            segments={[
              { label: "Confirmed", count: summary.confirmed_bookings, hex: "#00685f" },
              {
                label: "Partially Cancelled",
                count: summary.partially_cancelled_bookings,
                hex: "#4648d4",
              },
              { label: "Pending", count: summary.pending_bookings, hex: "#d97706" },
              { label: "Cancelled", count: summary.cancelled_bookings, hex: "#e11d48" },
              { label: "Expired", count: summary.expired_bookings, hex: "#64748b" },
              { label: "Failed", count: summary.failed_bookings, hex: "#9f1239" },
            ]}
          />
        </>
      )}

      {activeTab === "refunds" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <ReportKpiCard
              label="Total Refund Requests"
              value={formatCount(summary.total_refunds)}
              subtitle="All matching gateway refund records"
            />
            <ReportKpiCard
              label="Completed Refunds"
              value={formatCurrency(summary.completed_refund_amount || 0)}
              subtitle={`${formatCount(summary.completed_refunds_count)} settled refunds`}
              tone="emerald"
            />
            <ReportKpiCard
              label="Pending / Processing"
              value={formatCurrency(summary.pending_refund_amount || 0)}
              subtitle={`${formatCount(
                toNumber(summary.pending_refunds_count) +
                  toNumber(summary.processing_refunds_count)
              )} in progress`}
              tone="amber"
            />
            <ReportKpiCard
              label="Failed Refunds"
              value={formatCurrency(summary.failed_refund_amount || 0)}
              subtitle={`${formatCount(summary.failed_refunds_count)} failed attempts`}
              tone="rose"
            />
          </div>

          <StatusDistributionChart
            title="Refund Execution Status"
            subtitle="Distribution across refund gateway states"
            segments={[
              { label: "Completed", count: summary.completed_refunds_count, hex: "#00685f" },
              { label: "Pending", count: summary.pending_refunds_count, hex: "#d97706" },
              { label: "Processing", count: summary.processing_refunds_count, hex: "#4648d4" },
              { label: "Failed", count: summary.failed_refunds_count, hex: "#e11d48" },
            ]}
          />
        </>
      )}

      {activeTab === "events" && summary && !loading && !error && (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
            <ReportKpiCard
              label="Matching Events"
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
              label="Net Revenue"
              value={formatCurrency(summary.net_revenue || 0)}
              subtitle={`Platform fees ${formatCurrency(summary.platform_fees || 0)}`}
            />
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <HorizontalMetricBars
              title="Revenue by Event (Current Page)"
              subtitle="Net revenue across visible events"
              items={rows.slice(0, 6).map((evt) => ({
                label: evt.title,
                value: evt.net_revenue,
                meta: `${formatCount(evt.tickets_sold)}/${formatCount(evt.capacity)} seats`,
              }))}
              valueFormatter={(v) => formatCurrency(v)}
            />
            <StatusDistributionChart
              title="Event Lifecycle Distribution"
              subtitle="Breakdown across matching platform events"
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
                    <th className="px-4 py-3">Event / Organizer</th>
                    <th className="px-4 py-3">Customer</th>
                    <th className="px-4 py-3 text-right">Gross</th>
                    <th className="px-4 py-3 text-right">Fee / Tax</th>
                    <th className="px-4 py-3 text-right">Refunded</th>
                    <th className="px-4 py-3 text-right">Net</th>
                    <th className="px-4 py-3">Status</th>
                    <th className="px-4 py-3">Paid / Created</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.payment_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        <div>{item.booking_number || "—"}</div>
                        <div className="text-[11px] font-normal text-slate-400">
                          {item.transaction_id || item.payment_id.slice(0, 8)}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="font-medium text-[#141b2b]">{item.event_title || "—"}</div>
                        <div className="text-xs text-slate-500">{item.organizer_name || "—"}</div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer_email || ""}</div>
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#141b2b]">
                        {formatCurrency(item.amount)}
                      </td>
                      <td className="px-4 py-3 text-right text-xs tabular-nums text-slate-600">
                        <div>{formatCurrency(item.platform_fee)}</div>
                        <div className="text-slate-400">Tax {formatCurrency(item.tax)}</div>
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-rose-600">
                        {formatCurrency(item.refunded_amount)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#00685f]">
                        {formatCurrency(item.net_amount)}
                      </td>
                      <td className="px-4 py-3 space-y-1">
                        <div>
                          <ReportStatusBadge status={item.status} />
                        </div>
                        {item.allocation_status === "UNALLOCATED" && (
                          <div>
                            <ReportStatusBadge status="UNALLOCATED" />
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-500 whitespace-nowrap">
                        {formatDateTime(item.paid_at || item.created_at)}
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
                    <th className="px-4 py-3">Event / Organizer</th>
                    <th className="px-4 py-3">Customer</th>
                    <th className="px-4 py-3 text-right">Tickets (Active)</th>
                    <th className="px-4 py-3 text-right">Original</th>
                    <th className="px-4 py-3 text-right">Captured</th>
                    <th className="px-4 py-3 text-right">Net Paid</th>
                    <th className="px-4 py-3">Booking / Payment</th>
                    <th className="px-4 py-3">Created</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.booking_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        {item.booking_number}
                      </td>
                      <td className="px-4 py-3">
                        <div className="font-medium text-[#141b2b]">{item.event_title}</div>
                        <div className="text-xs text-slate-500">{item.organizer_name}</div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer_email || ""}</div>
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-700">
                        {item.booked_tickets}{" "}
                        <span className="text-xs text-slate-400">({item.active_tickets})</span>
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-600">
                        {formatCurrency(item.original_amount)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-[#141b2b]">
                        {formatCurrency(item.captured_amount)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#00685f]">
                        {formatCurrency(item.net_paid_amount)}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          <ReportStatusBadge status={item.booking_status} />
                          <ReportStatusBadge status={item.payment_status} />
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

            {activeTab === "refunds" && (
              <table className="min-w-full divide-y divide-slate-200 text-sm">
                <thead className="bg-slate-50 text-left text-xs font-semibold text-slate-600 uppercase tracking-wider">
                  <tr>
                    <th className="px-4 py-3">Booking / Gateway Ref</th>
                    <th className="px-4 py-3">Event / Organizer</th>
                    <th className="px-4 py-3">Customer</th>
                    <th className="px-4 py-3 text-right">Payment</th>
                    <th className="px-4 py-3 text-right">Refund</th>
                    <th className="px-4 py-3">Status</th>
                    <th className="px-4 py-3">Reason</th>
                    <th className="px-4 py-3">Processed / Requested</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.refund_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3 font-mono text-xs font-semibold text-[#141b2b]">
                        <div>{item.booking_number}</div>
                        <div className="text-[11px] font-normal text-slate-400">
                          {item.gateway_refund_id || item.refund_id.slice(0, 8)}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="font-medium text-[#141b2b]">{item.event_title}</div>
                        <div className="text-xs text-slate-500">{item.organizer_name}</div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="text-[#141b2b]">{item.customer_name || "—"}</div>
                        <div className="text-xs text-slate-500">{item.customer_email || ""}</div>
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-600">
                        {formatCurrency(item.payment_amount)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-rose-600">
                        {formatCurrency(item.refund_amount)}
                      </td>
                      <td className="px-4 py-3">
                        <ReportStatusBadge status={item.status} />
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-600 max-w-xs truncate" title={item.reason}>
                        {item.reason || "—"}
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-500 whitespace-nowrap">
                        {formatDateTime(item.processed_at || item.created_at)}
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
                    <th className="px-4 py-3">Event / Organizer</th>
                    <th className="px-4 py-3">Category / City</th>
                    <th className="px-4 py-3">Lifecycle</th>
                    <th className="px-4 py-3 text-right">Sold / Cap</th>
                    <th className="px-4 py-3 text-right">Checked-In</th>
                    <th className="px-4 py-3 text-right">Occupancy</th>
                    <th className="px-4 py-3 text-right">Gross</th>
                    <th className="px-4 py-3 text-right">Refunds</th>
                    <th className="px-4 py-3 text-right">Net Revenue</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {rows.map((item) => (
                    <tr key={item.event_id} className="hover:bg-slate-50/80">
                      <td className="px-4 py-3">
                        <div className="font-medium text-[#141b2b]">{item.title}</div>
                        <div className="text-xs text-slate-500">{item.organizer_name || "—"}</div>
                      </td>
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
                      <td className="px-4 py-3 text-right font-medium tabular-nums text-[#141b2b]">
                        {formatOccupancy(item.occupancy_rate)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-slate-700">
                        {formatCurrency(item.gross_revenue)}
                      </td>
                      <td className="px-4 py-3 text-right tabular-nums text-rose-600">
                        {formatCurrency(item.total_refunds)}
                      </td>
                      <td className="px-4 py-3 text-right font-semibold tabular-nums text-[#00685f]">
                        {formatCurrency(item.net_revenue)}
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
