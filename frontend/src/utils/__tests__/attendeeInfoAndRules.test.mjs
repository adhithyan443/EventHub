import test, { beforeEach } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import useEventCreationStore from "../../store/eventCreationStore.js";
import {
  MAX_RULES_LENGTH,
  buildAdminEventInitialFormData,
  buildAdminUpdateEventPayload,
  validateAttendeeInformation,
  validateEventForDraft,
  validateEventForPublish,
  validateEventRules,
} from "../eventValidation.js";

const buildValidEventArgs = (eventDetailsOverrides = {}) => ({
  basicInformation: {
    title: "Attendee Info & Rules Test Event",
    categoryId: "c1111111-1111-1111-1111-111111111111",
    description: "Testing attendee information and event rules end to end.",
    language: "English",
    bannerFile: { name: "banner.png", size: 2048, type: "image/png" },
    banner: "",
    ageRestriction: "All Ages",
  },
  locationType: "ONLINE",
  onlineUrl: "https://meet.eventhub.test/room",
  venue: {},
  dateTime: {
    eventDate: "2027-08-20",
    startTime: "10:00",
    endTime: "16:00",
    isAllDay: false,
  },
  eventDetails: {
    visibility: "PUBLIC",
    highlights: "Keynote",
    rules: "",
    attendeeInformation: "",
    contactInformation: { name: "", phone: "", email: "" },
    cancellationPolicy: {
      allowCancellation: true,
      cancellationDeadline: "48 hours before event",
      refundPolicy: "FULL",
      refundPercentage: 100,
      organizerPolicyAccepted: true,
    },
    ...eventDetailsOverrides,
  },
  ticketMode: "GENERAL",
  ticketTypes: [
    { name: "Standard", price: 300, capacity: 100, description: "Entry" },
  ],
  seatingConfig: { categories: [] },
  ticketSalesSettings: {
    salesStartDate: "2027-07-01",
    salesEndDate: "2027-08-19",
    maxTicketsPerBooking: 5,
  },
  isEditMode: false,
});

beforeEach(() => {
  useEventCreationStore.getState().resetForm();
});

test("store attendeeInformation: captures updates during event creation and preserves across draft hydration", () => {
  const store = useEventCreationStore.getState();
  assert.equal(store.eventDetails.attendeeInformation, "");
  assert.equal(store.eventDetails.rules, "");

  store.updateEventDetails({
    attendeeInformation: "Gates open 45 minutes early at Gate B.",
    rules: "Carry a valid government photo ID.",
  });

  const updated = useEventCreationStore.getState().eventDetails;
  assert.equal(updated.attendeeInformation, "Gates open 45 minutes early at Gate B.");
  assert.equal(updated.rules, "Carry a valid government photo ID.");

  // Draft hydration from PascalCase backend response
  store.hydrateForEdit({
    Event: {
      ID: "evt-hydrated-1",
      Title: "Hydrated Event",
      EventType: "ONLINE",
      OnlineURL: "https://meet.test/1",
      Rules: "No flash photography.",
      AttendeeInformation: "Join link activates 10 minutes before start.",
    },
    Schedule: { EventDate: "2027-08-20", IsAllDay: true },
    Setting: { SeatLayoutType: "GENERAL", BookingLimitPerUser: 2 },
    Cancellation: { CancellationAllowed: false, CancellationDeadlineHours: 0, RefundPolicy: "NO_REFUND", RefundPercentage: 0 },
    TicketTypes: [{ ID: "tt-1", Name: "Pass", Price: 100, TotalQuantity: 20 }],
  });

  const hydrated = useEventCreationStore.getState().eventDetails;
  assert.equal(hydrated.rules, "No flash photography.");
  assert.equal(hydrated.attendeeInformation, "Join link activates 10 minutes before start.");

  // Hydrating empty rules / attendee info stays empty cleanly
  store.hydrateForEdit({
    Event: {
      ID: "evt-hydrated-empty",
      Title: "Empty Notes Event",
      EventType: "ONLINE",
      OnlineURL: "https://meet.test/2",
      Rules: "",
      AttendeeInformation: "",
    },
    Schedule: { EventDate: "2027-08-20", IsAllDay: true },
    Setting: { SeatLayoutType: "GENERAL", BookingLimitPerUser: 2 },
    Cancellation: { CancellationAllowed: false, CancellationDeadlineHours: 0, RefundPolicy: "NO_REFUND", RefundPercentage: 0 },
    TicketTypes: [{ ID: "tt-1", Name: "Pass", Price: 100, TotalQuantity: 20 }],
  });

  const hydratedEmpty = useEventCreationStore.getState().eventDetails;
  assert.equal(hydratedEmpty.rules, "");
  assert.equal(hydratedEmpty.attendeeInformation, "");
});

test("rules & attendeeInformation validation: consistent across draft, publish, and standalone validators", () => {
  // Empty optional values are valid
  const emptyArgs = buildValidEventArgs({ rules: "", attendeeInformation: "" });
  assert.equal(validateEventRules(""), null);
  assert.equal(validateAttendeeInformation(""), null);
  assert.equal(validateEventForDraft(emptyArgs), null);
  assert.equal(validateEventForPublish(emptyArgs), null);

  // Valid populated values pass
  const validMaxRules = "a".repeat(MAX_RULES_LENGTH);
  const populatedArgs = buildValidEventArgs({
    rules: `  ${validMaxRules}  `,
    attendeeInformation: "Bring confirmation QR code and photo ID.",
  });
  assert.equal(validateEventRules(populatedArgs.eventDetails.rules), null);
  assert.equal(validateAttendeeInformation(populatedArgs.eventDetails.attendeeInformation), null);
  assert.equal(validateEventForDraft(populatedArgs), null);
  assert.equal(validateEventForPublish(populatedArgs), null);

  // Over-limit rules fail in both draft and publish
  const tooLongRules = "a".repeat(MAX_RULES_LENGTH + 1);
  const invalidArgs = buildValidEventArgs({ rules: tooLongRules });
  const expectedErr = `Event rules cannot exceed ${MAX_RULES_LENGTH} characters.`;
  assert.equal(validateEventRules(tooLongRules), expectedErr);
  assert.equal(validateEventForDraft(invalidArgs), expectedErr);
  assert.equal(validateEventForPublish(invalidArgs), expectedErr);

  // Non-string values rejected
  assert.equal(validateAttendeeInformation(12345), "Attendee information must be text.");
  assert.equal(validateEventRules(12345), "Event rules must be text.");
});

test("admin EditEventModal helpers: hydrate attendee_information/rules and preserve them on unrelated edits", () => {
  const listSummary = {
    id: "evt-admin-1",
    title: "Summit",
    description: "Desc",
    status: "PUBLISHED",
    event_type: "ONLINE",
  };
  const details = {
    event: {
      ID: "evt-admin-1",
      Title: "Summit",
      Description: "Desc",
      Status: "PUBLISHED",
      EventType: "ONLINE",
      Rules: "Original rules",
      AttendeeInformation: "Original arrival notes",
      Highlights: "Original highlight",
    },
  };

  const initial = buildAdminEventInitialFormData(listSummary, details);
  assert.equal(initial.rules, "Original rules");
  assert.equal(initial.attendee_information, "Original arrival notes");
  assert.equal(initial.highlights, "Original highlight");

  // Unrelated edit (title only) omits attendee_information, rules, and highlights
  const titleOnlyPayload = buildAdminUpdateEventPayload(
    { ...initial, title: "Updated Summit Title" },
    initial,
    { isDraft: false }
  );
  assert.equal(titleOnlyPayload.title, "Updated Summit Title");
  assert.equal("attendee_information" in titleOnlyPayload, false);
  assert.equal("rules" in titleOnlyPayload, false);
  assert.equal("highlights" in titleOnlyPayload, false);

  // Explicit attendee_information edit includes trimmed value
  const editedInfoPayload = buildAdminUpdateEventPayload(
    { ...initial, attendee_information: "  Check-in at Lobby B  " },
    initial,
    { isDraft: false }
  );
  assert.equal(editedInfoPayload.attendee_information, "Check-in at Lobby B");
  assert.equal("rules" in editedInfoPayload, false);

  // Clearing attendee_information sends empty string
  const clearedInfoPayload = buildAdminUpdateEventPayload(
    { ...initial, attendee_information: "   " },
    initial,
    { isDraft: false }
  );
  assert.equal(clearedInfoPayload.attendee_information, "");
});

test("EventDetailsContent display: does not use hardcoded venue rules or check-in instruction fallbacks", () => {
  const currentDir = path.dirname(fileURLToPath(import.meta.url));
  const eventDetailsContentPath = path.resolve(
    currentDir,
    "../../components/organizer/events/EventDetailsContent.jsx"
  );
  const source = fs.readFileSync(eventDetailsContentPath, "utf8");

  assert.equal(source.includes("Standard venue rules apply."), false);
  assert.equal(
    source.includes("Check-in instructions will be delivered with ticket confirmation."),
    false
  );
  assert.equal(source.includes("No event rules specified."), true);
  assert.equal(source.includes("No attendee information specified."), true);
});
