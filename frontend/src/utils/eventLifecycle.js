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

const DEFAULT_APP_UTC_OFFSET_MINUTES = 330; // Asia/Kolkata (UTC+05:30)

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

function toAppWallClockMs(now = new Date(), utcOffsetMinutes = DEFAULT_APP_UTC_OFFSET_MINUTES) {
  const date = now instanceof Date ? now : new Date(now);
  if (Number.isNaN(date.getTime())) return Number.NaN;
  return date.getTime() + utcOffsetMinutes * 60 * 1000;
}

/**
 * Fallback lifecycle evaluation matching backend Asia/Kolkata single-day semantics.
 * Used ONLY when backend `lifecycle_status` is absent (for example, optimistic publish
 * updates or legacy payloads). Does not apply client-side overnight rollover.
 */
export function resolveScheduleLifecycleFallback(schedule, now = new Date()) {
  if (!schedule) return "";

  const dateStr = schedule.event_date ?? schedule.EventDate;
  const ymd = parseEventDateYMD(dateStr);
  const nowWallMs = toAppWallClockMs(now);
  if (!ymd || Number.isNaN(nowWallMs)) return "";

  const isAllDay = Boolean(schedule.is_all_day ?? schedule.IsAllDay);
  const startOfDayMs = Date.UTC(ymd.year, ymd.month - 1, ymd.day, 0, 0, 0, 0);

  if (isAllDay) {
    const endExclusiveMs = Date.UTC(ymd.year, ymd.month - 1, ymd.day + 1, 0, 0, 0, 0);
    if (nowWallMs < startOfDayMs) return "UPCOMING";
    if (nowWallMs < endExclusiveMs) return "ONGOING";
    return "COMPLETED";
  }

  const startSec = parseClockSeconds(schedule.start_time ?? schedule.StartTime);
  const endSec = parseClockSeconds(schedule.end_time ?? schedule.EndTime);
  if (startSec === null || endSec === null || endSec <= startSec) {
    return "";
  }

  const startMs = startOfDayMs + startSec * 1000;
  const endMs = startOfDayMs + endSec * 1000;
  if (nowWallMs < startMs) return "UPCOMING";
  if (nowWallMs < endMs) return "ONGOING";
  return "COMPLETED";
}

export function resolveLifecycleFallback(publicationStatus, schedule, now = new Date()) {
  const pubStatus = String(publicationStatus || "").toUpperCase().trim();
  if (pubStatus === "CANCELLED") return "CANCELLED";
  if (pubStatus === "DRAFT") return "";
  if (pubStatus === "PUBLISHED") {
    return resolveScheduleLifecycleFallback(schedule, now);
  }
  return "";
}

/**
 * Authoritatively checks whether an event has completed using backend `lifecycle_status`
 * whenever present, falling back to single-day IST schedule evaluation only if omitted.
 */
export function isEventCompleted(event, rootWrapper = null, now = new Date()) {
  if (!event) return false;

  const pubStatus = getPublicationStatus(event);
  const lifecycleStatus = getLifecycleStatus(event, rootWrapper);

  if (lifecycleStatus === "COMPLETED") return true;
  if (lifecycleStatus === "UPCOMING" || lifecycleStatus === "ONGOING") return false;
  if (pubStatus === "CANCELLED" || lifecycleStatus === "CANCELLED") return false;
  if (pubStatus === "DRAFT") return false;

  return resolveScheduleLifecycleFallback(event.schedule ?? event.Schedule, now) === "COMPLETED";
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
