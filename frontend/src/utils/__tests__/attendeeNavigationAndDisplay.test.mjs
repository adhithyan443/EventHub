import test from "node:test";
import assert from "node:assert/strict";

import {
  isValidEventUUID,
  buildOrganizerAttendeesPath,
  resolveAttendeeEventIdFromSearchParams,
  extractFilenameFromDisposition,
} from "../attendeeNavigation.js";

import {
  ONLINE_STREAM_BOOKING_NOTICE,
  formatCustomerVenueLocation,
  formatCustomerFullVenue,
  shouldShowOnlineStreamURL,
  sanitizeExternalMeetingUrl,
  resolveConfirmedMeetingAccess,
} from "../eventDisplay.js";

test("isValidEventUUID validates standard UUID format and rejects malformed values", () => {
  assert.equal(isValidEventUUID("123e4567-e89b-12d3-a456-426614174000"), true);
  assert.equal(isValidEventUUID("  123E4567-E89B-12D3-A456-426614174000  "), true);
  assert.equal(isValidEventUUID(""), false);
  assert.equal(isValidEventUUID("ALL"), false);
  assert.equal(isValidEventUUID("not-a-uuid"), false);
  assert.equal(isValidEventUUID(null), false);
});

test("buildOrganizerAttendeesPath appends event_id only for valid UUIDs", () => {
  const validId = "123e4567-e89b-12d3-a456-426614174000";
  assert.equal(
    buildOrganizerAttendeesPath(validId, "/organizer/attendees"),
    `/organizer/attendees?event_id=${validId}`
  );
  assert.equal(
    buildOrganizerAttendeesPath("invalid-id", "/organizer/attendees"),
    "/organizer/attendees"
  );
  assert.equal(
    buildOrganizerAttendeesPath("", "/organizer/attendees"),
    "/organizer/attendees"
  );
});

test("resolveAttendeeEventIdFromSearchParams handles missing, ALL, valid, and invalid event_id cleanly", () => {
  assert.deepEqual(resolveAttendeeEventIdFromSearchParams(""), {
    eventId: "ALL",
    rawEventId: "",
    isInvalidParam: false,
  });

  assert.deepEqual(resolveAttendeeEventIdFromSearchParams("?event_id=ALL"), {
    eventId: "ALL",
    rawEventId: "",
    isInvalidParam: false,
  });

  const validId = "550e8400-e29b-41d4-a716-446655440000";
  assert.deepEqual(
    resolveAttendeeEventIdFromSearchParams(new URLSearchParams(`event_id=${validId}`)),
    {
      eventId: validId,
      rawEventId: validId,
      isInvalidParam: false,
    }
  );

  assert.deepEqual(
    resolveAttendeeEventIdFromSearchParams("?event_id=broken-id"),
    {
      eventId: "ALL",
      rawEventId: "broken-id",
      isInvalidParam: true,
    }
  );
});

test("extractFilenameFromDisposition safely parses attachment filename and falls back cleanly", () => {
  assert.equal(
    extractFilenameFromDisposition('attachment; filename="attendees-event-12345678-20261202.csv"', "fallback.csv"),
    "attendees-event-12345678-20261202.csv"
  );
  assert.equal(
    extractFilenameFromDisposition("attachment; filename*=UTF-8''attendees.csv", "fallback.csv"),
    "attendees.csv"
  );
  assert.equal(
    extractFilenameFromDisposition('attachment; filename="../../evil.csv"', "fallback.csv"),
    "....evil.csv"
  );
  assert.equal(extractFilenameFromDisposition("", "fallback.csv"), "fallback.csv");
});

test("customer venue display hides raw online_url and shows post-booking notice for ONLINE and HYBRID events", () => {
  const secretUrl = "https://zoom.us/j/secret-meeting-id";

  const onlineEvent = {
    event_type: "ONLINE",
    online_url: secretUrl,
  };
  assert.equal(formatCustomerVenueLocation(onlineEvent), "Online Event");
  const onlineFull = formatCustomerFullVenue(onlineEvent);
  assert.ok(onlineFull.includes(ONLINE_STREAM_BOOKING_NOTICE));
  assert.equal(onlineFull.includes(secretUrl), false);

  const hybridEvent = {
    event_type: "HYBRID",
    online_url: secretUrl,
    venue: {
      name: "Grand Convention Hall",
      address: "100 MG Road",
      city: "Bengaluru",
      state: "Karnataka",
      postal_code: "560001",
      country: "India",
    },
  };
  assert.equal(
    formatCustomerVenueLocation(hybridEvent),
    "Bengaluru, Karnataka + Online Stream"
  );
  const hybridFull = formatCustomerFullVenue(hybridEvent);
  assert.ok(hybridFull.includes("Grand Convention Hall"));
  assert.ok(hybridFull.includes("100 MG Road"));
  assert.ok(hybridFull.includes(ONLINE_STREAM_BOOKING_NOTICE));
  assert.equal(hybridFull.includes(secretUrl), false);

  const physicalEvent = {
    event_type: "PHYSICAL",
    venue: {
      name: "City Auditorium",
      city: "Kochi",
      state: "Kerala",
    },
  };
  assert.equal(formatCustomerVenueLocation(physicalEvent), "Kochi, Kerala");
  assert.equal(formatCustomerFullVenue(physicalEvent).includes(ONLINE_STREAM_BOOKING_NOTICE), false);
});

test("shouldShowOnlineStreamURL shows stream URL for both ONLINE and HYBRID organizer/admin views", () => {
  assert.equal(shouldShowOnlineStreamURL("ONLINE", "https://meet.example.com/1"), true);
  assert.equal(shouldShowOnlineStreamURL("HYBRID", "https://meet.example.com/2"), true);
  assert.equal(shouldShowOnlineStreamURL("hybrid", "https://meet.example.com/2"), true);
  assert.equal(shouldShowOnlineStreamURL("PHYSICAL", "https://meet.example.com/3"), false);
  assert.equal(shouldShowOnlineStreamURL("HYBRID", "   "), false);
  assert.equal(shouldShowOnlineStreamURL("ONLINE", ""), false);
});

test("sanitizeExternalMeetingUrl permits only http/https URLs", () => {
  assert.equal(
    sanitizeExternalMeetingUrl("https://meet.example.com/session?id=42"),
    "https://meet.example.com/session?id=42"
  );
  assert.equal(sanitizeExternalMeetingUrl("javascript:alert(1)"), "");
  assert.equal(sanitizeExternalMeetingUrl("data:text/html,xss"), "");
  assert.equal(sanitizeExternalMeetingUrl("not-a-url"), "");
});

test("resolveConfirmedMeetingAccess gates post-booking URL display strictly on confirmed active bookings", () => {
  const safeUrl = "https://meet.example.com/hybrid-room";
  const hybridEvent = { event_type: "HYBRID" };
  const activeTickets = [{ status: "VALID" }];

  assert.deepEqual(
    resolveConfirmedMeetingAccess(
      { status: "CONFIRMED", event_type: "HYBRID", online_url: safeUrl },
      hybridEvent,
      activeTickets
    ),
    { canShow: true, eventType: "HYBRID", onlineUrl: safeUrl }
  );

  assert.deepEqual(
    resolveConfirmedMeetingAccess(
      { status: "CONFIRMED", event_type: "ONLINE", online_url: safeUrl },
      { event_type: "ONLINE" },
      activeTickets
    ),
    { canShow: true, eventType: "ONLINE", onlineUrl: safeUrl }
  );

  for (const deniedStatus of ["PENDING", "FAILED", "CANCELLED", "REFUNDED"]) {
    assert.equal(
      resolveConfirmedMeetingAccess(
        { status: deniedStatus, event_type: "HYBRID", online_url: safeUrl },
        hybridEvent,
        activeTickets
      ).canShow,
      false,
      `status ${deniedStatus} must never expose meeting link`
    );
  }

  assert.equal(
    resolveConfirmedMeetingAccess(
      { status: "CONFIRMED", event_type: "HYBRID", online_url: safeUrl },
      hybridEvent,
      [{ status: "REFUNDED" }]
    ).canShow,
    false
  );

  assert.equal(
    resolveConfirmedMeetingAccess(
      { status: "CONFIRMED", event_type: "PHYSICAL", online_url: safeUrl },
      { event_type: "PHYSICAL" },
      activeTickets
    ).canShow,
    false
  );

  assert.equal(
    resolveConfirmedMeetingAccess(
      { status: "CONFIRMED", event_type: "HYBRID", online_url: "javascript:alert(1)" },
      hybridEvent,
      activeTickets
    ).canShow,
    false
  );
});
