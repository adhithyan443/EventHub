const UUID_REGEX = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export const isValidEventUUID = (value) => {
  if (typeof value !== "string") return false;
  return UUID_REGEX.test(value.trim());
};

/**
 * Builds the Organizer Attendees route, scoping to `event_id` when a valid UUID is provided.
 *
 * @param {string} eventId
 * @param {string} [basePath="/organizer/attendees"]
 * @returns {string}
 */
export const buildOrganizerAttendeesPath = (eventId, basePath = "/organizer/attendees") => {
  const cleanBase = typeof basePath === "string" && basePath.trim() ? basePath.trim() : "/organizer/attendees";
  if (typeof eventId !== "string") return cleanBase;
  const trimmed = eventId.trim();
  if (!isValidEventUUID(trimmed)) return cleanBase;
  return `${cleanBase}?event_id=${encodeURIComponent(trimmed)}`;
};

/**
 * Parses and validates the `event_id` query parameter for OrganizerAttendeesPage.
 * Preserves the default `"ALL"` selection when absent and flags malformed non-empty UUIDs.
 *
 * @param {URLSearchParams|string} searchParams
 * @returns {{ eventId: string, rawEventId: string, isInvalidParam: boolean }}
 */
export const resolveAttendeeEventIdFromSearchParams = (searchParams) => {
  let params;
  if (searchParams instanceof URLSearchParams) {
    params = searchParams;
  } else if (typeof searchParams === "string") {
    params = new URLSearchParams(searchParams.startsWith("?") ? searchParams.slice(1) : searchParams);
  } else {
    params = new URLSearchParams();
  }

  const rawValue = params.get("event_id");
  const trimmed = typeof rawValue === "string" ? rawValue.trim() : "";

  if (!trimmed || trimmed.toUpperCase() === "ALL") {
    return {
      eventId: "ALL",
      rawEventId: "",
      isInvalidParam: false,
    };
  }

  if (!isValidEventUUID(trimmed)) {
    return {
      eventId: "ALL",
      rawEventId: trimmed,
      isInvalidParam: true,
    };
  }

  return {
    eventId: trimmed,
    rawEventId: trimmed,
    isInvalidParam: false,
  };
};

/**
 * Safely extracts an attachment filename from a Content-Disposition header.
 *
 * @param {string|undefined} disposition
 * @param {string} fallbackFilename
 * @returns {string}
 */
export const extractFilenameFromDisposition = (disposition, fallbackFilename) => {
  if (typeof disposition === "string" && disposition.trim()) {
    const match = disposition.match(/filename\*?=(?:UTF-8''|["']?)([^"';\r\n]+)["']?/i);
    if (match && match[1]) {
      const cleaned = match[1].trim().replace(/[/\\]/g, "");
      if (cleaned) return cleaned;
    }
  }
  return fallbackFilename;
};
