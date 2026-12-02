import test, { beforeEach } from "node:test";
import assert from "node:assert/strict";

import useEventCreationStore from "../../store/eventCreationStore.js";
import {
  buildAdminEventInitialFormData,
  buildAdminUpdateEventPayload,
  buildCancellationPayload,
  extractAdminCancellationFromEvent,
  normalizeHydratedCancellationPolicy,
  synchronizeAdminCancellationFields,
  synchronizeCancellationPolicy,
  validateAdminCancellationForm,
  validateCancellationPolicy,
  validateEventForDraft,
  validateEventForPublish,
} from "../eventValidation.js";

const buildBaseEventArgs = (policyOverrides = {}) => ({
  basicInformation: {
    title: "Cancellation Policy Test Event",
    categoryId: "c1111111-1111-1111-1111-111111111111",
    description: "Testing refund policy validation across draft and publish.",
    language: "English",
    bannerFile: { name: "banner.png", size: 2048, type: "image/png" },
    banner: "",
    ageRestriction: "All Ages",
  },
  locationType: "ONLINE",
  onlineUrl: "https://meet.eventhub.test/session-1",
  venue: {},
  dateTime: {
    eventDate: "2027-06-15",
    startTime: "10:00",
    endTime: "14:00",
    isAllDay: false,
  },
  eventDetails: {
    visibility: "PUBLIC",
    highlights: "",
    rules: "",
    contactInformation: { name: "", phone: "", email: "" },
    cancellationPolicy: {
      allowCancellation: true,
      cancellationDeadline: "48 hours before event",
      refundPolicy: "PARTIAL",
      refundPercentage: 50,
      organizerPolicyAccepted: true,
      ...policyOverrides,
    },
  },
  ticketMode: "GENERAL",
  ticketTypes: [
    { name: "Standard", price: 500, capacity: 100, description: "Entry pass" },
  ],
  seatingConfig: { categories: [] },
  ticketSalesSettings: {
    salesStartDate: "2027-05-01",
    salesEndDate: "2027-06-14",
    maxTicketsPerBooking: 5,
  },
  isEditMode: false,
});

beforeEach(() => {
  useEventCreationStore.getState().resetForm();
});

test("validateCancellationPolicy & draft/publish validation: PARTIAL boundaries 0, 1, 99, 100", () => {
  for (const pct of [1, 99]) {
    const args = buildBaseEventArgs({ refundPolicy: "PARTIAL", refundPercentage: pct });
    assert.equal(validateCancellationPolicy(args.eventDetails.cancellationPolicy), null);
    assert.equal(validateEventForDraft(args), null);
    assert.equal(validateEventForPublish(args), null);
  }

  for (const pct of [0, 100, -1, 101]) {
    const args = buildBaseEventArgs({ refundPolicy: "PARTIAL", refundPercentage: pct });
    assert.equal(
      validateCancellationPolicy(args.eventDetails.cancellationPolicy),
      "Partial refund percentage must be between 1% and 99%."
    );
    assert.equal(
      validateEventForDraft(args),
      "Partial refund percentage must be between 1% and 99%."
    );
    assert.equal(
      validateEventForPublish(args),
      "Partial refund percentage must be between 1% and 99%."
    );
  }

  const emptyArgs = buildBaseEventArgs({ refundPolicy: "PARTIAL", refundPercentage: "" });
  assert.equal(
    validateCancellationPolicy(emptyArgs.eventDetails.cancellationPolicy),
    "Please enter a partial refund percentage between 1% and 99%."
  );

  const floatArgs = buildBaseEventArgs({ refundPolicy: "PARTIAL", refundPercentage: 50.5 });
  assert.equal(
    validateCancellationPolicy(floatArgs.eventDetails.cancellationPolicy),
    "Partial refund percentage must be a whole number between 1% and 99%."
  );
});

test("validateCancellationPolicy & draft/publish validation: FULL=100, NO_REFUND=0, disabled", () => {
  const fullValid = buildBaseEventArgs({ refundPolicy: "FULL", refundPercentage: 100 });
  assert.equal(validateCancellationPolicy(fullValid.eventDetails.cancellationPolicy), null);
  assert.equal(validateEventForDraft(fullValid), null);
  assert.equal(validateEventForPublish(fullValid), null);

  const fullInvalid = buildBaseEventArgs({ refundPolicy: "FULL", refundPercentage: 80 });
  assert.equal(
    validateCancellationPolicy(fullInvalid.eventDetails.cancellationPolicy),
    "Full refund policy requires a 100% refund percentage."
  );

  const noRefundValid = buildBaseEventArgs({ refundPolicy: "NO_REFUND", refundPercentage: 0 });
  assert.equal(validateCancellationPolicy(noRefundValid.eventDetails.cancellationPolicy), null);
  assert.equal(validateEventForDraft(noRefundValid), null);
  assert.equal(validateEventForPublish(noRefundValid), null);

  const noRefundInvalid = buildBaseEventArgs({ refundPolicy: "NO_REFUND", refundPercentage: 25 });
  assert.equal(
    validateCancellationPolicy(noRefundInvalid.eventDetails.cancellationPolicy),
    "No refund policy requires a 0% refund percentage."
  );

  const disabledValid = buildBaseEventArgs({
    allowCancellation: false,
    cancellationDeadline: "",
    refundPolicy: "NO_REFUND",
    refundPercentage: 0,
  });
  assert.equal(validateCancellationPolicy(disabledValid.eventDetails.cancellationPolicy), null);
  assert.equal(validateEventForDraft(disabledValid), null);
  assert.equal(validateEventForPublish(disabledValid), null);
  assert.deepEqual(buildCancellationPayload(disabledValid.eventDetails.cancellationPolicy), {
    cancellation_allowed: false,
    cancellation_deadline_hours: 0,
    refund_policy: "NO_REFUND",
    refund_percentage: 0,
  });

  const disabledInvalidPct = buildBaseEventArgs({
    allowCancellation: false,
    cancellationDeadline: "",
    refundPolicy: "NO_REFUND",
    refundPercentage: 50,
  });
  assert.equal(
    validateCancellationPolicy(disabledInvalidPct.eventDetails.cancellationPolicy),
    "When cancellation is disabled, refund percentage must be 0%."
  );

  const disabledInvalidPolicy = buildBaseEventArgs({
    allowCancellation: false,
    cancellationDeadline: "",
    refundPolicy: "PARTIAL",
    refundPercentage: 0,
  });
  assert.equal(
    validateCancellationPolicy(disabledInvalidPolicy.eventDetails.cancellationPolicy),
    "When cancellation is disabled, refund policy must be No Refund."
  );
});

test("synchronizeCancellationPolicy & store: switching between all policies without inventing 80%", () => {
  // Start from FULL with no prior valid PARTIAL percentage
  const fromFullToPartial = synchronizeCancellationPolicy(
    {
      allowCancellation: true,
      cancellationDeadline: "48 hours before event",
      refundPolicy: "FULL",
      refundPercentage: 100,
      organizerPolicyAccepted: false,
    },
    { refundPolicy: "PARTIAL" }
  );
  assert.equal(fromFullToPartial.refundPolicy, "PARTIAL");
  assert.equal(fromFullToPartial.refundPercentage, "");

  // Start from NO_REFUND with no prior valid PARTIAL percentage
  const fromNoRefundToPartial = synchronizeCancellationPolicy(
    {
      allowCancellation: true,
      cancellationDeadline: "24 hours before event",
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
      organizerPolicyAccepted: true,
    },
    { refundPolicy: "PARTIAL" }
  );
  assert.equal(fromNoRefundToPartial.refundPolicy, "PARTIAL");
  assert.equal(fromNoRefundToPartial.refundPercentage, "");

  // Store full round-trip: PARTIAL(65) -> FULL(100) -> NO_REFUND(0) -> PARTIAL(65 preserved) -> disabled -> enabled
  const store = useEventCreationStore.getState();

  store.updateCancellationPolicy({ refundPolicy: "PARTIAL", refundPercentage: 65 });
  assert.equal(useEventCreationStore.getState().eventDetails.cancellationPolicy.refundPercentage, 65);

  store.updateCancellationPolicy({ refundPolicy: "FULL" });
  let cp = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(cp.refundPolicy, "FULL");
  assert.equal(cp.refundPercentage, 100);

  store.updateCancellationPolicy({ refundPolicy: "NO_REFUND" });
  cp = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(cp.refundPolicy, "NO_REFUND");
  assert.equal(cp.refundPercentage, 0);

  store.updateCancellationPolicy({ refundPolicy: "PARTIAL" });
  cp = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(cp.refundPolicy, "PARTIAL");
  assert.equal(cp.refundPercentage, 65);

  // Disabling cancellation normalizes policy=NO_REFUND, deadline="", percentage=0
  store.updateCancellationPolicy({ allowCancellation: false });
  cp = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.deepEqual(cp, {
    allowCancellation: false,
    cancellationDeadline: "",
    refundPolicy: "NO_REFUND",
    refundPercentage: 0,
    organizerPolicyAccepted: false,
  });

  // Re-enabling keeps normalized NO_REFUND/0 until changed
  store.updateCancellationPolicy({ allowCancellation: true });
  cp = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(cp.allowCancellation, true);
  assert.equal(cp.refundPolicy, "NO_REFUND");
  assert.equal(cp.refundPercentage, 0);
});

test("legacy draft hydration: normalizeHydratedCancellationPolicy & hydrateForEdit", () => {
  // 1. Legacy disabled draft with stale deadline/policy/percentage -> normalized cleanly
  assert.deepEqual(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: false,
      CancellationDeadlineHours: 24,
      RefundPolicy: "PARTIAL",
      RefundPercentage: 80,
    }),
    {
      allowCancellation: false,
      cancellationDeadline: "",
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
      organizerPolicyAccepted: true,
    }
  );

  // 2. Legacy PARTIAL with invalid percentage (0, 100, undefined) -> does NOT default to 80
  for (const invalidPct of [0, 100, null, undefined]) {
    const res = normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 48,
      RefundPolicy: "PARTIAL",
      RefundPercentage: invalidPct,
    });
    assert.equal(res.refundPolicy, "PARTIAL");
    assert.equal(res.refundPercentage, "");
  }

  // 3. Valid PARTIAL preserves exact percentage
  assert.deepEqual(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 168,
      RefundPolicy: "PARTIAL",
      RefundPercentage: 45,
    }),
    {
      allowCancellation: true,
      cancellationDeadline: "7 days before event",
      refundPolicy: "PARTIAL",
      refundPercentage: 45,
      organizerPolicyAccepted: true,
    }
  );

  // 4. Legacy FULL with non-100 or NO_REFUND with non-0 normalize immediately
  assert.equal(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 24,
      RefundPolicy: "FULL",
      RefundPercentage: 0,
    }).refundPercentage,
    100
  );
  assert.equal(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 24,
      RefundPolicy: "NO_REFUND",
      RefundPercentage: 50,
    }).refundPercentage,
    0
  );

  // 5. Legacy empty RefundPolicy infers safely without fabricating 80%
  assert.deepEqual(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 48,
      RefundPolicy: "",
      RefundPercentage: 70,
    }),
    {
      allowCancellation: true,
      cancellationDeadline: "48 hours before event",
      refundPolicy: "PARTIAL",
      refundPercentage: 70,
      organizerPolicyAccepted: true,
    }
  );
  assert.deepEqual(
    normalizeHydratedCancellationPolicy({
      CancellationAllowed: true,
      CancellationDeadlineHours: 0,
      RefundPolicy: "",
      RefundPercentage: null,
    }),
    {
      allowCancellation: true,
      cancellationDeadline: "",
      refundPolicy: "",
      refundPercentage: "",
      organizerPolicyAccepted: true,
    }
  );

  // 6. Store hydrateForEdit integrates normalized policy & clears remembered partial on FULL draft
  useEventCreationStore.getState().hydrateForEdit({
    Event: { ID: "evt-legacy-1", Title: "Legacy Draft", EventType: "ONLINE", OnlineURL: "https://meet.test/1" },
    Schedule: { EventDate: "2027-07-10", IsAllDay: true },
    Setting: { SeatLayoutType: "GENERAL", BookingLimitPerUser: 2, SalesStartDate: "2027-06-01", SalesEndDate: "2027-07-09" },
    Cancellation: {
      CancellationAllowed: true,
      CancellationDeadlineHours: 24,
      RefundPolicy: "FULL",
      RefundPercentage: 0,
    },
    TicketTypes: [{ ID: "tt-1", Name: "Pass", Price: 100, TotalQuantity: 50 }],
  });

  const hydrated = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.deepEqual(hydrated, {
    allowCancellation: true,
    cancellationDeadline: "24 hours before event",
    refundPolicy: "FULL",
    refundPercentage: 100,
    organizerPolicyAccepted: true,
  });

  // Switching from hydrated FULL to PARTIAL must NOT invent 80%
  useEventCreationStore.getState().updateCancellationPolicy({ refundPolicy: "PARTIAL" });
  const afterSwitch = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(afterSwitch.refundPolicy, "PARTIAL");
  assert.equal(afterSwitch.refundPercentage, "");
});

test("new event store initial state: does NOT silently default PARTIAL to 80% and blocks draft/publish until entered", () => {
  const initialPolicy = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(initialPolicy.allowCancellation, true);
  assert.equal(initialPolicy.cancellationDeadline, "48 hours before event");
  assert.equal(initialPolicy.refundPolicy, "PARTIAL");
  assert.equal(initialPolicy.refundPercentage, "");
  assert.equal(initialPolicy.organizerPolicyAccepted, false);

  const initialErr = validateCancellationPolicy(initialPolicy);
  assert.equal(initialErr, "Please enter a partial refund percentage between 1% and 99%.");

  const argsWithInitialPolicy = buildBaseEventArgs(initialPolicy);
  assert.equal(validateEventForDraft(argsWithInitialPolicy), initialErr);
  assert.equal(validateEventForPublish(argsWithInitialPolicy), initialErr);

  // Explicit valid percentage unblocks draft & publish
  useEventCreationStore.getState().updateCancellationPolicy({
    refundPercentage: 55,
    organizerPolicyAccepted: true,
  });
  const updatedPolicy = useEventCreationStore.getState().eventDetails.cancellationPolicy;
  assert.equal(validateCancellationPolicy(updatedPolicy), null);
  assert.equal(validateEventForPublish(buildBaseEventArgs(updatedPolicy)), null);

  // Hydrating existing valid draft with 80% preserves actual saved value
  useEventCreationStore.getState().hydrateForEdit({
    Event: { ID: "evt-saved-80", Title: "Saved 80 Draft", EventType: "ONLINE", OnlineURL: "https://meet.test/1" },
    Schedule: { EventDate: "2027-07-10", IsAllDay: true },
    Setting: { SeatLayoutType: "GENERAL", BookingLimitPerUser: 2, SalesStartDate: "2027-06-01", SalesEndDate: "2027-07-09" },
    Cancellation: {
      CancellationAllowed: true,
      CancellationDeadlineHours: 48,
      RefundPolicy: "PARTIAL",
      RefundPercentage: 80,
    },
    TicketTypes: [{ ID: "tt-1", Name: "Pass", Price: 100, TotalQuantity: 50 }],
  });
  assert.equal(
    useEventCreationStore.getState().eventDetails.cancellationPolicy.refundPercentage,
    80
  );
});

test("admin EditEventModal helpers: hydrate from real data, avoid fake defaults, and preserve untouched cancellation", () => {
  // 1. Summary row without cancellation does NOT fabricate 80% / 24h / PARTIAL / 10 limit
  const summaryOnly = {
    id: "evt-summary-1",
    title: "Draft From List",
    description: "Desc",
    status: "DRAFT",
    event_type: "PHYSICAL",
  };
  const unhydrated = buildAdminEventInitialFormData(summaryOnly);
  assert.equal(unhydrated.hasCancellationData, false);
  assert.equal(unhydrated.cancellation_allowed, null);
  assert.equal(unhydrated.cancellation_deadline_hours, "");
  assert.equal(unhydrated.refund_policy, "");
  assert.equal(unhydrated.refund_percentage, "");
  assert.equal(unhydrated.booking_limit_per_user, "");

  // Editing unrelated field without hydrated cancellation omits all cancellation keys
  const summaryPayload = buildAdminUpdateEventPayload(
    { ...unhydrated, title: "Renamed Draft" },
    unhydrated,
    { isDraft: true }
  );
  assert.equal("cancellation_allowed" in summaryPayload, false);
  assert.equal("cancellation_deadline_hours" in summaryPayload, false);
  assert.equal("refund_policy" in summaryPayload, false);
  assert.equal("refund_percentage" in summaryPayload, false);

  // 2. Full details with real custom cancellation (35% / 72h) hydrates accurately without overwriting with 80%/24h
  const details = {
    event: { ID: "evt-1", Title: "Draft", Description: "Desc", Status: "DRAFT", EventType: "ONLINE" },
    setting: { BookingLimitPerUser: 4 },
    cancellation: {
      CancellationAllowed: true,
      CancellationDeadlineHours: 72,
      RefundPolicy: "PARTIAL",
      RefundPercentage: 35,
    },
  };
  const hydratedInitial = buildAdminEventInitialFormData(summaryOnly, details);
  assert.equal(hydratedInitial.hasCancellationData, true);
  assert.equal(hydratedInitial.cancellation_allowed, true);
  assert.equal(hydratedInitial.cancellation_deadline_hours, 72);
  assert.equal(hydratedInitial.refund_policy, "PARTIAL");
  assert.equal(hydratedInitial.refund_percentage, 35);
  assert.equal(hydratedInitial.booking_limit_per_user, 4);

  // Updating unrelated metadata (title) keeps cancellation keys out of payload
  const titleOnlyPayload = buildAdminUpdateEventPayload(
    { ...hydratedInitial, title: "Updated Title Only" },
    hydratedInitial,
    { isDraft: true }
  );
  assert.equal("cancellation_allowed" in titleOnlyPayload, false);
  assert.equal("refund_policy" in titleOnlyPayload, false);

  // 3. Synchronizing policies & validating invalid combinations
  const switchedFull = synchronizeAdminCancellationFields(hydratedInitial, { refundPolicy: "FULL" }, 35);
  assert.equal(switchedFull.refund_policy, "FULL");
  assert.equal(switchedFull.refund_percentage, 100);
  assert.equal(validateAdminCancellationForm(switchedFull), null);

  const switchedBackPartial = synchronizeAdminCancellationFields(switchedFull, { refundPolicy: "PARTIAL" }, 35);
  assert.equal(switchedBackPartial.refund_policy, "PARTIAL");
  assert.equal(switchedBackPartial.refund_percentage, 35);
  assert.equal(validateAdminCancellationForm(switchedBackPartial), null);

  const invalidPartial100 = synchronizeAdminCancellationFields(switchedBackPartial, { refundPercentage: 100 });
  assert.equal(
    validateAdminCancellationForm(invalidPartial100),
    "Partial refund percentage must be between 1% and 99%."
  );

  const disabledForm = synchronizeAdminCancellationFields(switchedBackPartial, { allowCancellation: false });
  assert.equal(disabledForm.cancellation_allowed, false);
  assert.equal(disabledForm.cancellation_deadline_hours, 0);
  assert.equal(disabledForm.refund_policy, "NO_REFUND");
  assert.equal(disabledForm.refund_percentage, 0);
  assert.equal(validateAdminCancellationForm(disabledForm), null);

  const disabledPayload = buildAdminUpdateEventPayload(disabledForm, hydratedInitial, { isDraft: true });
  assert.equal(disabledPayload.cancellation_allowed, false);
  assert.equal(disabledPayload.cancellation_deadline_hours, 0);
  assert.equal(disabledPayload.refund_policy, "NO_REFUND");
  assert.equal(disabledPayload.refund_percentage, 0);

  // Legacy invalid partial (100 in DB) hydrates to "" rather than 80
  const legacyInvalid = extractAdminCancellationFromEvent(summaryOnly, {
    cancellation: {
      CancellationAllowed: true,
      CancellationDeadlineHours: 24,
      RefundPolicy: "PARTIAL",
      RefundPercentage: 100,
    },
  });
  assert.equal(legacyInvalid.refund_policy, "PARTIAL");
  assert.equal(legacyInvalid.refund_percentage, "");
  assert.equal(
    validateAdminCancellationForm(buildAdminEventInitialFormData(summaryOnly, {
      cancellation: { CancellationAllowed: true, CancellationDeadlineHours: 24, RefundPolicy: "PARTIAL", RefundPercentage: 100 },
    })),
    "Please enter a partial refund percentage between 1% and 99%."
  );
});

