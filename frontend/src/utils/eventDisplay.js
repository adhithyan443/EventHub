/**
 * Public-safe and organizer/admin display helpers for physical, online, and hybrid venues.
 */

export const ONLINE_STREAM_BOOKING_NOTICE = "Online stream access will be provided after booking";

const normalizeEventType = (eventType) => String(eventType || "").trim().toUpperCase();

const buildPhysicalSummary = (venue) => {
  if (!venue) return "";
  const parts = [venue.city, venue.state].filter(Boolean);
  if (parts.length > 0) return parts.join(", ");
  return venue.name || "";
};

const buildPhysicalFullLines = (venue) => {
  if (!venue) return [];
  return [
    venue.name,
    venue.address,
    [venue.city, venue.state, venue.postal_code].filter(Boolean).join(", "),
    venue.country,
  ].filter(Boolean);
};

/**
 * Formats the concise public location string on CustomerEventDetailsPage.
 * Never reveals private streaming URLs before booking.
 */
export const formatCustomerVenueLocation = (event) => {
  if (!event) return "Venue TBA";
  const eventType = normalizeEventType(event.event_type);

  if (eventType === "ONLINE") {
    return "Online Event";
  }

  const physicalSummary = buildPhysicalSummary(event.venue);
  if (eventType === "HYBRID") {
    return physicalSummary ? `${physicalSummary} + Online Stream` : "Hybrid Event (Venue + Online)";
  }

  return physicalSummary || "Venue TBA";
};

/**
 * Formats the detailed public venue & online access block on CustomerEventDetailsPage.
 * Never exposes `online_url` prior to booking confirmation.
 */
export const formatCustomerFullVenue = (event) => {
  if (!event) return "Venue details to be announced";
  const eventType = normalizeEventType(event.event_type);

  if (eventType === "ONLINE") {
    return `Online Event\n${ONLINE_STREAM_BOOKING_NOTICE}`;
  }

  const lines = buildPhysicalFullLines(event.venue);
  if (eventType === "HYBRID") {
    const venueBlock = lines.length > 0 ? lines.join("\n") : "Physical venue details to be announced";
    return `${venueBlock}\n${ONLINE_STREAM_BOOKING_NOTICE}`;
  }

  if (lines.length > 0) {
    return lines.join("\n");
  }

  return "Venue details to be announced";
};

/**
 * Determines whether the authorized organizer/admin view should show the online stream URL.
 */
export const shouldShowOnlineStreamURL = (eventType, onlineUrl) => {
  const normalized = normalizeEventType(eventType);
  if (normalized !== "ONLINE" && normalized !== "HYBRID") {
    return false;
  }
  return typeof onlineUrl === "string" && onlineUrl.trim().length > 0;
};

/**
 * Validates that an external meeting URL uses safe http/https protocols.
 */
export const sanitizeExternalMeetingUrl = (url) => {
  if (typeof url !== "string") return "";
  const trimmed = url.trim();
  if (!trimmed) return "";
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
      return parsed.toString();
    }
  } catch {
    return "";
  }
  return "";
};

/**
 * Resolves whether an authenticated customer should be shown the post-booking meeting link.
 * Enforces UI gating matching backend rules: active confirmed ONLINE/HYBRID bookings only.
 */
export const resolveConfirmedMeetingAccess = (booking, event, tickets = []) => {
  if (!booking || typeof booking !== "object") {
    return { canShow: false, eventType: "", onlineUrl: "" };
  }

  const bookingStatus = normalizeEventType(booking.Status || booking.status);
  if (bookingStatus !== "CONFIRMED" && bookingStatus !== "PARTIALLY_CANCELLED") {
    return { canShow: false, eventType: "", onlineUrl: "" };
  }

  if (Array.isArray(tickets) && tickets.length > 0) {
    const hasActiveTicket = tickets.some((tk) => {
      const tkStatus = normalizeEventType(tk?.Status || tk?.status);
      return tkStatus !== "CANCELLED" && tkStatus !== "REFUNDED";
    });
    if (!hasActiveTicket) {
      return { canShow: false, eventType: "", onlineUrl: "" };
    }
  }

  const eventType = normalizeEventType(
    booking.event_type || booking.EventType || event?.event_type || event?.EventType
  );
  if (eventType !== "ONLINE" && eventType !== "HYBRID") {
    return { canShow: false, eventType, onlineUrl: "" };
  }

  const safeUrl = sanitizeExternalMeetingUrl(booking.online_url || booking.OnlineURL);
  if (!safeUrl) {
    return { canShow: false, eventType, onlineUrl: "" };
  }

  return {
    canShow: true,
    eventType,
    onlineUrl: safeUrl,
  };
};
