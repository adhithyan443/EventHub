/**
 * Shared utilities for Admin & Organizer Reports, query parameter serialization,
 * status badge styling, metric formatting, and formula-safe CSV handling.
 */

export const REPORT_DATE_PRESETS = [
  { id: "ALL", label: "All Time" },
  { id: "TODAY", label: "Today" },
  { id: "LAST_7_DAYS", label: "Last 7 Days" },
  { id: "THIS_MONTH", label: "This Month" },
  { id: "LAST_30_DAYS", label: "Last 30 Days" },
  { id: "YTD", label: "Year to Date" },
];

const pad2 = (n) => String(n).padStart(2, "0");

export const formatCalendarDate = (date) => {
  if (!(date instanceof Date) || Number.isNaN(date.getTime())) return "";
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
};

/**
 * Returns YYYY-MM-DD startDate/endDate range strings for a named preset.
 */
export const getReportDateRange = (presetId, nowInput = new Date()) => {
  const now = nowInput instanceof Date ? new Date(nowInput.getTime()) : new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const todayStr = formatCalendarDate(today);

  switch (presetId) {
    case "TODAY":
      return { startDate: todayStr, endDate: todayStr };
    case "LAST_7_DAYS": {
      const start = new Date(today);
      start.setDate(start.getDate() - 6);
      return { startDate: formatCalendarDate(start), endDate: todayStr };
    }
    case "THIS_MONTH": {
      const start = new Date(today.getFullYear(), today.getMonth(), 1);
      return { startDate: formatCalendarDate(start), endDate: todayStr };
    }
    case "LAST_30_DAYS": {
      const start = new Date(today);
      start.setDate(start.getDate() - 29);
      return { startDate: formatCalendarDate(start), endDate: todayStr };
    }
    case "YTD": {
      const start = new Date(today.getFullYear(), 0, 1);
      return { startDate: formatCalendarDate(start), endDate: todayStr };
    }
    case "ALL":
    default:
      return { startDate: "", endDate: "" };
  }
};

/**
 * Builds clean query parameters accepted by Backend ReportHandler endpoints.
 * Strictly omits organizerId unless allowOrganizer is explicitly true (Admin role only).
 */
export const buildReportQueryParams = (
  filters = {},
  { allowOrganizer = false, includePagination = true } = {}
) => {
  const params = {};

  if (includePagination) {
    const parsedPage = Number(filters.page);
    if (Number.isInteger(parsedPage) && parsedPage > 0) {
      params.page = parsedPage;
    }
    const parsedLimit = Number(filters.limit);
    if (Number.isInteger(parsedLimit) && parsedLimit > 0 && parsedLimit <= 100) {
      params.limit = parsedLimit;
    }
  }

  const startDate = String(filters.startDate || filters.from || "").trim();
  const endDate = String(filters.endDate || filters.to || "").trim();
  if (startDate) params.startDate = startDate;
  if (endDate) params.endDate = endDate;

  if (allowOrganizer) {
    const organizerId = String(filters.organizerId || filters.organizer_id || "").trim();
    if (organizerId && organizerId.toUpperCase() !== "ALL") {
      params.organizerId = organizerId;
    }
  }

  const eventId = String(filters.eventId || filters.event_id || "").trim();
  if (eventId && eventId.toUpperCase() !== "ALL") {
    params.eventId = eventId;
  }

  const enumFields = [
    ["paymentStatus", filters.paymentStatus || filters.payment_status],
    ["bookingStatus", filters.bookingStatus || filters.booking_status],
    ["refundStatus", filters.refundStatus || filters.refund_status],
    ["checkInStatus", filters.checkInStatus || filters.check_in_status],
    ["status", filters.status],
  ];

  for (const [key, rawValue] of enumFields) {
    const normalized = String(rawValue || "").trim().toUpperCase();
    if (normalized && normalized !== "ALL") {
      params[key] = normalized;
    }
  }

  const category = String(filters.category || "").trim();
  if (category && category.toUpperCase() !== "ALL") {
    params.category = category;
  }

  const city = String(filters.city || "").trim();
  if (city && city.toUpperCase() !== "ALL") {
    params.city = city;
  }

  const search = String(filters.search || "").trim();
  if (search) {
    params.search = search;
  }

  return params;
};

export const unwrapReportData = (payload) => {
  if (!payload || typeof payload !== "object") return {};
  return payload.data && typeof payload.data === "object" ? payload.data : payload;
};

export const formatCount = (value) => {
  const num = Number(value);
  if (!Number.isFinite(num)) return "0";
  return new Intl.NumberFormat("en-IN").format(num);
};

export const toNumber = (value) => {
  if (value === null || value === undefined || value === "") return 0;
  const parsed = typeof value === "number" ? value : Number.parseFloat(String(value));
  return Number.isFinite(parsed) ? parsed : 0;
};

export const formatOccupancy = (rate) => {
  if (rate === null || rate === undefined || rate === "") return "—";
  const num = Number.parseFloat(String(rate));
  if (!Number.isFinite(num)) return "—";
  return `${num.toFixed(1)}%`;
};

export const getReportStatusBadgeClass = (status) => {
  const normalized = String(status || "").trim().toUpperCase();
  switch (normalized) {
    case "SUCCESS":
    case "CONFIRMED":
    case "COMPLETED":
    case "USED":
    case "CHECKED_IN":
    case "ACCOUNTED":
    case "ACTIVE":
    case "PUBLISHED":
      return "bg-emerald-50 text-emerald-700 border-emerald-200";
    case "PENDING":
    case "PROCESSING":
    case "PENDING_REFUND":
    case "UPCOMING":
    case "ONGOING":
    case "VALID":
    case "DRAFT":
      return "bg-amber-50 text-amber-700 border-amber-200";
    case "PARTIALLY_CANCELLED":
    case "REFUNDED":
    case "PARTIAL":
    case "FULL":
      return "bg-indigo-50 text-indigo-700 border-indigo-200";
    case "FAILED":
    case "CANCELLED":
    case "EXPIRED":
    case "REFUND_REQUIRED":
    case "UNALLOCATED":
      return "bg-rose-50 text-rose-700 border-rose-200";
    default:
      return "bg-slate-100 text-slate-700 border-slate-200";
  }
};

export const formatStatusLabel = (status) => {
  const normalized = String(status || "").trim();
  if (!normalized) return "—";
  return normalized
    .toLowerCase()
    .split("_")
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ");
};

/**
 * Neutralizes spreadsheet formula injection for untrusted CSV strings,
 * matching backend sanitizeCSVCell behavior including leading spaces/tabs/CR.
 */
export const sanitizeCsvCell = (value) => {
  if (value === null || value === undefined) return "";
  const str = String(value);
  if (str === "") return "";
  const trimmedLeft = str.replace(/^ +/, "");
  const isFormulaStart = (input) =>
    input.length > 0 && ["=", "+", "-", "@", "\t", "\r"].includes(input[0]);

  if (isFormulaStart(str) || isFormulaStart(trimmedLeft)) {
    return `'${str}`;
  }
  return str;
};

/**
 * Safely extracts and sanitizes a download filename from a Content-Disposition header.
 */
export const extractFilenameFromDisposition = (headerValue, fallbackFilename) => {
  const cleanFallback = fallbackFilename || "report.csv";
  if (!headerValue || typeof headerValue !== "string") return cleanFallback;

  const utf8Match = headerValue.match(/filename\*=UTF-8''([^;\n]+)/i);
  const stdMatch = headerValue.match(/filename="?([^";\n]+)"?/i);
  const raw = utf8Match?.[1] || stdMatch?.[1];
  if (!raw) return cleanFallback;

  let decoded = raw.trim();
  try {
    decoded = decodeURIComponent(decoded);
  } catch {
    // Keep trimmed raw if URI decoding fails
  }

  const safe = Array.from(decoded)
    .filter((ch) => {
      const code = ch.charCodeAt(0);
      return (
        code >= 32 &&
        code !== 127 &&
        !"/\\\"<>:|?*".includes(ch)
      );
    })
    .join("")
    .trim();

  return safe || cleanFallback;
};

/**
 * Downloads a server-streamed CSV blob response and decodes JSON error bodies cleanly.
 */
export const downloadReportCsvFromBlob = async ({
  requestFn,
  fallbackFilename = "report.csv",
}) => {
  try {
    const response = await requestFn();
    const filename = extractFilenameFromDisposition(
      response.headers?.["content-disposition"],
      fallbackFilename
    );

    const blob = new Blob([response.data], { type: "text/csv;charset=utf-8" });
    const downloadUrl = window.URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = downloadUrl;
    link.setAttribute("download", filename);
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.URL.revokeObjectURL(downloadUrl);

    return { filename };
  } catch (err) {
    if (err.response?.data instanceof Blob) {
      try {
        const text = await err.response.data.text();
        const parsed = JSON.parse(text);
        if (parsed?.message || parsed?.error) {
          err.message = parsed.message || parsed.error;
        }
      } catch {
        // Keep original error message if error body is non-JSON
      }
    }
    throw err;
  }
};

export const normalizeEntityOptions = (rawPayload, listKey, idFields, labelFields, fallbackLabel) => {
  const candidates = [
    rawPayload?.data?.[listKey],
    rawPayload?.[listKey],
    rawPayload?.data,
    rawPayload,
  ];
  const rawList = candidates.find((item) => Array.isArray(item)) || [];

  return rawList
    .map((entry) => {
      if (!entry || typeof entry !== "object") return null;
      const id = idFields.map((k) => entry[k]).find((v) => v !== undefined && v !== null && String(v).trim() !== "");
      if (!id) return null;
      const label = labelFields
        .map((k) => entry[k])
        .find((v) => typeof v === "string" && v.trim() !== "");
      return {
        value: String(id),
        label: label ? label.trim() : fallbackLabel,
      };
    })
    .filter(Boolean);
};

