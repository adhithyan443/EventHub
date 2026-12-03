/**
 * Shared Event Lifecycle & Publication Status Helpers
 *
 * Keeps publication status (`DRAFT`, `PUBLISHED`, `CANCELLED`) separate from
 * time-derived lifecycle status (`UPCOMING`, `ONGOING`, `COMPLETED`, `CANCELLED`).
 */

export function getPublicationStatus(event) {
  return String(event?.Status ?? event?.status ?? "")
    .toUpperCase()
    .trim();
}

export function getLifecycleStatus(event, rootWrapper = null) {
  return String(
    event?.LifecycleStatus ??
      event?.lifecycle_status ??
      rootWrapper?.lifecycle_status ??
      rootWrapper?.LifecycleStatus ??
      ""
  )
    .toUpperCase()
    .trim();
}

/**
 * Returns the primary display status badge key for an event.
 * - CANCELLED -> "CANCELLED"
 * - DRAFT -> "DRAFT"
 * - PUBLISHED -> lifecycle status ("UPCOMING" | "ONGOING" | "COMPLETED") if present,
 *                else falls back to "PUBLISHED".
 */
export function getEffectiveEventStatus(event, rootWrapper = null) {
  const pubStatus = getPublicationStatus(event);
  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);

  if (pubStatus === "CANCELLED" || lifecycleStatus === "CANCELLED") {
    return "CANCELLED";
  }

  if (pubStatus === "DRAFT") {
    return "DRAFT";
  }

  if (pubStatus === "PUBLISHED") {
    return lifecycleStatus || "PUBLISHED";
  }

  return lifecycleStatus || pubStatus || "DRAFT";
}

/**
 * Ticket check-in is allowed ONLY for PUBLISHED events in UPCOMING or ONGOING lifecycle.
 */
export function canScanEventTickets(event, rootWrapper = null) {
  if (!event) return false;
  const pubStatus = getPublicationStatus(event);
  if (pubStatus !== "PUBLISHED") return false;

  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);
  return lifecycleStatus === "UPCOMING" || lifecycleStatus === "ONGOING";
}

/**
 * Event cancellation is allowed ONLY for PUBLISHED events that have not concluded.
 */
export function canCancelEvent(event, rootWrapper = null) {
  if (!event) return false;
  const pubStatus = getPublicationStatus(event);
  if (pubStatus !== "PUBLISHED") return false;

  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);
  return lifecycleStatus === "UPCOMING" || lifecycleStatus === "ONGOING";
}

/**
 * Default backend APP_TIMEZONE ("Asia/Kolkata").
 * Limitation: Public/organizer event APIs do not currently return the server's
 * configured APP_TIMEZONE or a precomputed sales_status, so client fallback helpers
 * use DEFAULT_APP_TIMEZONE only when no timezone metadata is present in payloads.
 */
export const DEFAULT_APP_TIMEZONE = "Asia/Kolkata";

function resolveEffectiveTimeZone(sourceOrWrapper = null, explicitTimeZone = "") {
  const candidate =
    explicitTimeZone ||
    sourceOrWrapper?.app_timezone ||
    sourceOrWrapper?.AppTimezone ||
    sourceOrWrapper?.timezone ||
    sourceOrWrapper?.Timezone ||
    DEFAULT_APP_TIMEZONE;
  return String(candidate).trim() || DEFAULT_APP_TIMEZONE;
}

function parseEventDateYMD(rawDate) {
  if (!rawDate || typeof rawDate !== "string") return null;
  const datePart = rawDate.trim().split("T")[0];
  const parts = datePart.split("-");
  if (parts.length !== 3) return null;

  const year = Number.parseInt(parts[0], 10);
  const month = Number.parseInt(parts[1], 10);
  const day = Number.parseInt(parts[2], 10);
  if (!Number.isFinite(year) || !Number.isFinite(month) || !Number.isFinite(day)) {
    return null;
  }
  if (year <= 0 || month < 1 || month > 12 || day < 1 || day > 31) {
    return null;
  }
  return { year, month, day };
}

function formatYMD({ year, month, day }) {
  return `${String(year).padStart(4, "0")}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
}

function parseClockSeconds(rawClock) {
  if (!rawClock || typeof rawClock !== "string") return null;
  const match = rawClock.trim().match(/(?:^|T)(\d{2}):(\d{2})(?::(\d{2}))?/);
  if (!match) return null;

  const hours = Number.parseInt(match[1], 10);
  const minutes = Number.parseInt(match[2], 10);
  const seconds = Number.parseInt(match[3] || "0", 10);
  if (hours > 23 || minutes > 59 || seconds > 59) {
    return null;
  }
  return hours * 3600 + minutes * 60 + seconds;
}

function getWallClockInTimeZone(now = new Date(), timeZone = DEFAULT_APP_TIMEZONE) {
  const date = now instanceof Date ? now : new Date(now);
  if (Number.isNaN(date.getTime())) return null;

  const formatter = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  const parts = formatter.formatToParts(date);
  const lookup = {};
  for (const part of parts) {
    if (part.type !== "literal") {
      lookup[part.type] = Number.parseInt(part.value, 10);
    }
  }
  if (!Number.isFinite(lookup.year) || !Number.isFinite(lookup.month) || !Number.isFinite(lookup.day)) {
    return null;
  }
  const hour = Number.isFinite(lookup.hour) ? lookup.hour % 24 : 0;
  const minute = Number.isFinite(lookup.minute) ? lookup.minute : 0;
  const second = Number.isFinite(lookup.second) ? lookup.second : 0;

  return {
    ymd: formatYMD({ year: lookup.year, month: lookup.month, day: lookup.day }),
    wallMs: Date.UTC(lookup.year, lookup.month - 1, lookup.day, hour, minute, second, 0),
  };
}

/**
 * Resolves sales-window calendar boundaries in the target IANA timezone without browser-local math:
 * - sales_start_date: sales upcoming strictly before 00:00:00 on sales_start_date.
 * - sales_end_date: sales closed at or after 00:00:00 on the day after sales_end_date (exclusive).
 * Matches backend domain.IsBeforeSalesStartDate / domain.IsAfterSalesEndDate.
 */
export function getSalesWindowState(setting, now = new Date(), timeZone = DEFAULT_APP_TIMEZONE) {
  if (!setting) {
    return { isSalesUpcoming: false, isSalesClosed: false };
  }

  const effectiveTZ = resolveEffectiveTimeZone(null, timeZone);
  const wallNow = getWallClockInTimeZone(now, effectiveTZ);
  if (!wallNow) {
    return { isSalesUpcoming: false, isSalesClosed: false };
  }

  const startYMD = parseEventDateYMD(setting.sales_start_date ?? setting.SalesStartDate);
  const endYMD = parseEventDateYMD(setting.sales_end_date ?? setting.SalesEndDate);

  const isSalesUpcoming = Boolean(startYMD && wallNow.ymd < formatYMD(startYMD));
  const isSalesClosed = Boolean(endYMD && wallNow.ymd > formatYMD(endYMD));

  return { isSalesUpcoming, isSalesClosed };
}

export function getSalesStatus(event, rootWrapper = null) {
  return String(
    event?.sales_status ??
      event?.SalesStatus ??
      rootWrapper?.sales_status ??
      rootWrapper?.SalesStatus ??
      ""
  )
    .toUpperCase()
    .trim();
}

/**
 * Resolves sales window display flags (`isSalesUpcoming`, `isSalesClosed`).
 * Uses backend `sales_status` ("UPCOMING" | "OPEN" | "CLOSED") authoritatively when
 * present, falling back to `getSalesWindowState` only for legacy payloads.
 */
export function resolveSalesWindowFlags(event, now = new Date(), timeZone = DEFAULT_APP_TIMEZONE) {
  const salesStatus = getSalesStatus(event);
  if (salesStatus === "UPCOMING") {
    return { isSalesUpcoming: true, isSalesClosed: false };
  }
  if (salesStatus === "CLOSED") {
    return { isSalesUpcoming: false, isSalesClosed: true };
  }
  if (salesStatus === "OPEN") {
    return { isSalesUpcoming: false, isSalesClosed: false };
  }

  return getSalesWindowState(event?.setting ?? event?.Setting, now, resolveEffectiveTimeZone(event, timeZone));
}

/**
 * Fallback lifecycle evaluation matching backend single-day semantics in the target timezone.
 * Used ONLY when backend `lifecycle_status` is absent (for example, optimistic publish
 * updates or legacy payloads). Does not apply client-side overnight rollover.
 */
export function resolveScheduleLifecycleFallback(schedule, now = new Date(), timeZone = DEFAULT_APP_TIMEZONE) {
  if (!schedule) return "";

  const dateStr = schedule.event_date ?? schedule.EventDate;
  const ymd = parseEventDateYMD(dateStr);
  const wallNow = getWallClockInTimeZone(now, resolveEffectiveTimeZone(null, timeZone));
  if (!ymd || !wallNow) return "";

  const isAllDay = Boolean(schedule.is_all_day ?? schedule.IsAllDay);
  const startOfDayMs = Date.UTC(ymd.year, ymd.month - 1, ymd.day, 0, 0, 0, 0);

  if (isAllDay) {
    const endExclusiveMs = Date.UTC(ymd.year, ymd.month - 1, ymd.day + 1, 0, 0, 0, 0);
    if (wallNow.wallMs < startOfDayMs) return "UPCOMING";
    if (wallNow.wallMs < endExclusiveMs) return "ONGOING";
    return "COMPLETED";
  }

  const startSec = parseClockSeconds(schedule.start_time ?? schedule.StartTime);
  const endSec = parseClockSeconds(schedule.end_time ?? schedule.EndTime);
  if (startSec === null || endSec === null || endSec <= startSec) {
    return "";
  }

  const startMs = startOfDayMs + startSec * 1000;
  const endMs = startOfDayMs + endSec * 1000;
  if (wallNow.wallMs < startMs) return "UPCOMING";
  if (wallNow.wallMs < endMs) return "ONGOING";
  return "COMPLETED";
}

export function resolveLifecycleFallback(publicationStatus, schedule, now = new Date(), timeZone = DEFAULT_APP_TIMEZONE) {
  const pubStatus = String(publicationStatus || "").toUpperCase().trim();
  if (pubStatus === "CANCELLED") return "CANCELLED";
  if (pubStatus === "DRAFT") return "";
  if (pubStatus === "PUBLISHED") {
    return resolveScheduleLifecycleFallback(schedule, now, timeZone);
  }
  return "";
}

/**
 * Authoritatively checks whether an event has completed using backend `lifecycle_status`
 * whenever present, falling back to single-day schedule evaluation only if omitted.
 */
export function isEventCompleted(event, rootWrapper = null, now = new Date(), timeZone = "") {
  if (!event) return false;

  const pubStatus = getPublicationStatus(event);
  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);

  if (lifecycleStatus === "COMPLETED") return true;
  if (lifecycleStatus === "UPCOMING" || lifecycleStatus === "ONGOING") return false;
  if (pubStatus === "CANCELLED" || lifecycleStatus === "CANCELLED") return false;
  if (pubStatus === "DRAFT") return false;

  const effectiveTZ = resolveEffectiveTimeZone(event, timeZone) || resolveEffectiveTimeZone(rootWrapper, timeZone);
  return resolveScheduleLifecycleFallback(event.schedule ?? event.Schedule, now, effectiveTZ) === "COMPLETED";
}

export function getScanDisabledReason(event, rootWrapper = null) {
  if (!event) return "Select an event to scan tickets.";
  const pubStatus = getPublicationStatus(event);
  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);

  if (pubStatus === "DRAFT") {
    return "Draft events cannot be scanned. Publish the event before checking in attendees.";
  }
  if (pubStatus === "CANCELLED" || lifecycleStatus === "CANCELLED") {
    return "This event has been cancelled. Ticket scanning and manual check-in are disabled.";
  }
  if (lifecycleStatus === "COMPLETED") {
    return "This event has already completed. Ticket scanning and manual check-in are disabled.";
  }
  if (pubStatus === "PUBLISHED" && !lifecycleStatus) {
    return "This event has a missing or invalid schedule. Ticket scanning is unavailable.";
  }
  return "";
}
