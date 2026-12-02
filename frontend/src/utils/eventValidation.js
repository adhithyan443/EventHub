import {
  TICKET_MODES,
  isOnlineEvent,
  isPhysicalEvent,
  isHybridEvent,
  parseAgeRestriction,
} from "../constants/eventConstants.js";

export const isUUID = (str) =>
  typeof str === "string" &&
  /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
    str
  );

export const MAX_HIGHLIGHTS_LENGTH = 1000;
export const MAX_RULES_LENGTH = 1000;

export const VALID_VISIBILITIES = ["PUBLIC", "PRIVATE"];
export const VALID_REFUND_POLICIES = ["FULL", "PARTIAL", "NO_REFUND"];
export const VALID_CANCELLATION_DEADLINES = [
  "24 hours before event",
  "48 hours before event",
  "7 days before event",
  "14 days before event",
];

export const validateEventRules = (rules) => {
  if (rules === undefined || rules === null) {
    return null;
  }
  if (typeof rules !== "string") {
    return "Event rules must be text.";
  }
  if (rules.trim().length > MAX_RULES_LENGTH) {
    return `Event rules cannot exceed ${MAX_RULES_LENGTH} characters.`;
  }
  return null;
};

export const validateAttendeeInformation = (attendeeInfo) => {
  if (attendeeInfo === undefined || attendeeInfo === null) {
    return null;
  }
  if (typeof attendeeInfo !== "string") {
    return "Attendee information must be text.";
  }
  return null;
};

export const isValidPartialRefundPercentage = (value) => {
  if (value === "" || value === null || value === undefined) {
    return false;
  }
  if (typeof value === "string" && value.trim() === "") {
    return false;
  }
  const num = Number(value);
  return Number.isInteger(num) && num >= 1 && num <= 99;
};

export const mapHoursToCancellationDeadline = (hours) => {
  const numHours = Number(hours);
  if (numHours === 24) return "24 hours before event";
  if (numHours === 48) return "48 hours before event";
  if (numHours === 168) return "7 days before event";
  if (numHours === 336) return "14 days before event";
  return "";
};

/**
 * Synchronizes cancellation policy fields immediately whenever a toggle,
 * policy selection, or refund percentage changes.
 */
export const synchronizeCancellationPolicy = (
  currentPolicy = {},
  policyUpdates = {},
  lastValidPartialPercentage = null
) => {
  const prev =
    currentPolicy && typeof currentPolicy === "object" ? currentPolicy : {};
  const updates =
    policyUpdates && typeof policyUpdates === "object" ? policyUpdates : {};

  const hasAllowUpdate = Object.prototype.hasOwnProperty.call(
    updates,
    "allowCancellation"
  );
  const allowCancellation = hasAllowUpdate
    ? Boolean(updates.allowCancellation)
    : Boolean(prev.allowCancellation);

  const organizerPolicyAccepted = Object.prototype.hasOwnProperty.call(
    updates,
    "organizerPolicyAccepted"
  )
    ? Boolean(updates.organizerPolicyAccepted)
    : Boolean(prev.organizerPolicyAccepted);

  if (!allowCancellation) {
    return {
      allowCancellation: false,
      cancellationDeadline: "",
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
      organizerPolicyAccepted,
    };
  }

  const hasPolicyUpdate = Object.prototype.hasOwnProperty.call(
    updates,
    "refundPolicy"
  );
  const prevNormPolicy = String(prev.refundPolicy || "").trim().toUpperCase();
  const rawNextPolicy = hasPolicyUpdate ? updates.refundPolicy : prev.refundPolicy;
  const normPolicy = String(rawNextPolicy || "").trim().toUpperCase();

  const cancellationDeadline = Object.prototype.hasOwnProperty.call(
    updates,
    "cancellationDeadline"
  )
    ? updates.cancellationDeadline || ""
    : prev.cancellationDeadline || "";

  let refundPercentage;
  const hasPercentageUpdate = Object.prototype.hasOwnProperty.call(
    updates,
    "refundPercentage"
  );

  if (normPolicy === "FULL") {
    refundPercentage = 100;
  } else if (normPolicy === "NO_REFUND") {
    refundPercentage = 0;
  } else if (normPolicy === "PARTIAL") {
    if (hasPercentageUpdate) {
      const raw = updates.refundPercentage;
      if (
        raw === "" ||
        raw === null ||
        raw === undefined ||
        (typeof raw === "string" && raw.trim() === "")
      ) {
        refundPercentage = "";
      } else {
        const parsed = Number(raw);
        refundPercentage = Number.isNaN(parsed) ? "" : parsed;
      }
    } else if (hasPolicyUpdate && prevNormPolicy !== "PARTIAL") {
      if (isValidPartialRefundPercentage(lastValidPartialPercentage)) {
        refundPercentage = Number(lastValidPartialPercentage);
      } else if (isValidPartialRefundPercentage(prev.refundPercentage)) {
        refundPercentage = Number(prev.refundPercentage);
      } else {
        refundPercentage = "";
      }
    } else if (
      prev.refundPercentage === "" ||
      prev.refundPercentage === null ||
      prev.refundPercentage === undefined
    ) {
      refundPercentage = "";
    } else {
      refundPercentage = prev.refundPercentage;
    }
  } else {
    refundPercentage = hasPercentageUpdate ? updates.refundPercentage ?? "" : "";
  }

  return {
    allowCancellation: true,
    cancellationDeadline,
    refundPolicy: normPolicy,
    refundPercentage,
    organizerPolicyAccepted,
  };
};

const normalizeCancellationRecord = (cancellation) => {
  if (!cancellation || typeof cancellation !== "object") {
    return {
      allowCancellation: false,
      deadlineHours: 0,
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
    };
  }

  const allowCancellation = Boolean(
    cancellation.CancellationAllowed ?? cancellation.cancellation_allowed
  );

  if (!allowCancellation) {
    return {
      allowCancellation: false,
      deadlineHours: 0,
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
    };
  }

  const rawHours =
    cancellation.CancellationDeadlineHours ??
    cancellation.cancellation_deadline_hours ??
    0;
  const parsedHours = Number(rawHours);
  const deadlineHours =
    Number.isInteger(parsedHours) && parsedHours > 0 ? parsedHours : "";

  const rawPolicy = String(
    cancellation.RefundPolicy ?? cancellation.refund_policy ?? ""
  )
    .trim()
    .toUpperCase();
  const rawPct =
    cancellation.RefundPercentage ?? cancellation.refund_percentage;
  const hasRawPct =
    rawPct !== "" &&
    rawPct !== null &&
    rawPct !== undefined &&
    !(typeof rawPct === "string" && rawPct.trim() === "");
  const pctNum = hasRawPct ? Number(rawPct) : NaN;

  let refundPolicy = rawPolicy;
  let refundPercentage;

  if (rawPolicy === "FULL") {
    refundPercentage = 100;
  } else if (rawPolicy === "NO_REFUND") {
    refundPercentage = 0;
  } else if (rawPolicy === "PARTIAL") {
    refundPercentage = isValidPartialRefundPercentage(pctNum) ? pctNum : "";
  } else if (rawPolicy === "") {
    if (isValidPartialRefundPercentage(pctNum)) {
      refundPolicy = "PARTIAL";
      refundPercentage = pctNum;
    } else if (pctNum === 100) {
      refundPolicy = "FULL";
      refundPercentage = 100;
    } else if (pctNum === 0) {
      refundPolicy = "NO_REFUND";
      refundPercentage = 0;
    } else {
      refundPolicy = "";
      refundPercentage = "";
    }
  } else {
    refundPolicy = "";
    refundPercentage = "";
  }

  return {
    allowCancellation: true,
    deadlineHours,
    refundPolicy,
    refundPercentage,
  };
};

/**
 * Safely normalizes legacy backend cancellation records during edit-mode hydration
 * without fabricating an arbitrary percentage default.
 */
export const normalizeHydratedCancellationPolicy = (cancellation) => {
  const normalized = normalizeCancellationRecord(cancellation);
  if (!normalized.allowCancellation) {
    return {
      allowCancellation: false,
      cancellationDeadline: "",
      refundPolicy: "NO_REFUND",
      refundPercentage: 0,
      organizerPolicyAccepted: true,
    };
  }

  return {
    allowCancellation: true,
    cancellationDeadline: mapHoursToCancellationDeadline(normalized.deadlineHours),
    refundPolicy: normalized.refundPolicy,
    refundPercentage: normalized.refundPercentage,
    organizerPolicyAccepted: true,
  };
};

const validateEnabledRefundFields = (refundPolicy, rawPct) => {
  const normPolicy = String(refundPolicy || "").trim().toUpperCase();
  const hasRawPct =
    rawPct !== undefined &&
    rawPct !== null &&
    !(typeof rawPct === "string" && rawPct.trim() === "");
  const refundPct = hasRawPct ? Number(rawPct) : NaN;

  if (!normPolicy || !VALID_REFUND_POLICIES.includes(normPolicy)) {
    return "Please select a valid refund policy.";
  }

  if (normPolicy === "FULL" && (!hasRawPct || refundPct !== 100)) {
    return "Full refund policy requires a 100% refund percentage.";
  }

  if (normPolicy === "PARTIAL") {
    if (!hasRawPct || !Number.isFinite(refundPct)) {
      return "Please enter a partial refund percentage between 1% and 99%.";
    }
    if (!Number.isInteger(refundPct)) {
      return "Partial refund percentage must be a whole number between 1% and 99%.";
    }
    if (refundPct < 1 || refundPct > 99) {
      return "Partial refund percentage must be between 1% and 99%.";
    }
  }

  if (normPolicy === "NO_REFUND" && (!hasRawPct || refundPct !== 0)) {
    return "No refund policy requires a 0% refund percentage.";
  }

  return null;
};

/**
 * Validates cancellation policy configuration consistently across Step 2, draft saves, and publishing.
 */
export const validateCancellationPolicy = (cancellationPolicy) => {
  if (!cancellationPolicy || typeof cancellationPolicy !== "object") {
    return "Cancellation policy is required.";
  }

  if (typeof cancellationPolicy.allowCancellation !== "boolean") {
    return "Please select whether ticket cancellation is allowed.";
  }

  const normPolicy = String(cancellationPolicy.refundPolicy || "")
    .trim()
    .toUpperCase();
  const rawPct = cancellationPolicy.refundPercentage;
  const hasRawPct =
    rawPct !== undefined &&
    rawPct !== null &&
    !(typeof rawPct === "string" && rawPct.trim() === "");
  const refundPct = hasRawPct ? Number(rawPct) : NaN;

  if (!cancellationPolicy.allowCancellation) {
    const rawDeadline = cancellationPolicy.cancellationDeadline;
    const hasDeadline =
      rawDeadline !== undefined &&
      rawDeadline !== null &&
      String(rawDeadline).trim() !== "" &&
      String(rawDeadline).trim() !== "0";

    if (hasDeadline) {
      return "When cancellation is disabled, cancellation deadline must be 0.";
    }
    if (normPolicy && normPolicy !== "NO_REFUND") {
      return "When cancellation is disabled, refund policy must be No Refund.";
    }
    if (hasRawPct && refundPct !== 0) {
      return "When cancellation is disabled, refund percentage must be 0%.";
    }
    return null;
  }

  if (
    !VALID_CANCELLATION_DEADLINES.includes(
      cancellationPolicy.cancellationDeadline
    )
  ) {
    return "Please select a valid cancellation deadline.";
  }

  return validateEnabledRefundFields(normPolicy, rawPct);
};

export const extractAdminCancellationFromEvent = (ev, details = null) => {
  const cancellationRecord =
    details?.cancellation ??
    details?.Cancellation ??
    ev?.cancellation ??
    ev?.Cancellation ??
    null;

  if (cancellationRecord && typeof cancellationRecord === "object") {
    const norm = normalizeCancellationRecord(cancellationRecord);
    return {
      hasCancellationData: true,
      cancellation_allowed: norm.allowCancellation,
      cancellation_deadline_hours: norm.deadlineHours,
      refund_policy: norm.refundPolicy,
      refund_percentage: norm.refundPercentage,
    };
  }

  const hasFlatFields =
    ev &&
    typeof ev === "object" &&
    (ev.cancellation_allowed !== undefined ||
      ev.CancellationAllowed !== undefined);

  if (hasFlatFields) {
    const norm = normalizeCancellationRecord(ev);
    return {
      hasCancellationData: true,
      cancellation_allowed: norm.allowCancellation,
      cancellation_deadline_hours: norm.deadlineHours,
      refund_policy: norm.refundPolicy,
      refund_percentage: norm.refundPercentage,
    };
  }

  return {
    hasCancellationData: false,
    cancellation_allowed: null,
    cancellation_deadline_hours: "",
    refund_policy: "",
    refund_percentage: "",
  };
};

export const buildAdminEventInitialFormData = (ev, details = null) => {
  const sourceEvent = details?.event || ev || {};
  const sourceContact = details?.contact || ev?.contact || {};
  const sourceSetting = details?.setting || ev?.setting || {};
  const sourceSchedule = details?.schedule || ev?.schedule || {};
  const cancellationState = extractAdminCancellationFromEvent(ev, details);

  const eventDateRaw =
    sourceSchedule.EventDate ??
    sourceSchedule.event_date ??
    sourceEvent.event_date ??
    ev?.event_date;
  const startTimeRaw =
    sourceSchedule.StartTime ??
    sourceSchedule.start_time ??
    sourceEvent.start_time ??
    ev?.start_time;
  const endTimeRaw =
    sourceSchedule.EndTime ??
    sourceSchedule.end_time ??
    sourceEvent.end_time ??
    ev?.end_time;
  const bookingLimitRaw =
    sourceSetting.BookingLimitPerUser ??
    sourceSetting.booking_limit_per_user ??
    sourceEvent.booking_limit_per_user ??
    ev?.booking_limit_per_user;

  return {
    title: sourceEvent.Title ?? sourceEvent.title ?? "",
    description: sourceEvent.Description ?? sourceEvent.description ?? "",
    banner_url: sourceEvent.BannerURL ?? sourceEvent.banner_url ?? "",
    language: sourceEvent.Language ?? sourceEvent.language ?? "",
    age_restriction:
      sourceEvent.AgeRestriction ?? sourceEvent.age_restriction ?? 0,
    highlights: sourceEvent.Highlights ?? sourceEvent.highlights ?? "",
    rules: sourceEvent.Rules ?? sourceEvent.rules ?? "",
    attendee_information:
      sourceEvent.AttendeeInformation ??
      sourceEvent.attendee_information ??
      "",

    contact_name:
      sourceContact.Name ??
      sourceContact.name ??
      ev?.contact_name ??
      "",
    contact_phone:
      sourceContact.Phone ??
      sourceContact.phone ??
      ev?.contact_phone ??
      "",
    contact_email:
      sourceContact.Email ??
      sourceContact.email ??
      ev?.contact_email ??
      "",

    // Draft-only structural fields
    category_id: sourceEvent.CategoryID ?? sourceEvent.category_id ?? ev?.category_id ?? "",
    event_type:
      sourceEvent.EventType ?? sourceEvent.event_type ?? ev?.event_type ?? "PHYSICAL",
    online_url: sourceEvent.OnlineURL ?? sourceEvent.online_url ?? ev?.online_url ?? "",
    event_date: eventDateRaw ? String(eventDateRaw).split("T")[0] : "",
    start_time: startTimeRaw ? String(startTimeRaw).substring(11, 16) : "",
    end_time: endTimeRaw ? String(endTimeRaw).substring(11, 16) : "",
    is_all_day: Boolean(
      sourceSchedule.IsAllDay ?? sourceSchedule.is_all_day ?? sourceEvent.is_all_day ?? ev?.is_all_day
    ),
    booking_limit_per_user:
      bookingLimitRaw !== undefined && bookingLimitRaw !== null && bookingLimitRaw !== ""
        ? bookingLimitRaw
        : "",
    ...cancellationState,
  };
};

export const synchronizeAdminCancellationFields = (
  currentFormData,
  updates,
  lastValidPartialPercentage = null
) => {
  const normalizedUpdates = {};
  if (updates && typeof updates === "object") {
    if (Object.prototype.hasOwnProperty.call(updates, "allowCancellation")) {
      normalizedUpdates.allowCancellation = updates.allowCancellation;
    } else if (
      Object.prototype.hasOwnProperty.call(updates, "cancellation_allowed")
    ) {
      normalizedUpdates.allowCancellation = updates.cancellation_allowed;
    }

    if (Object.prototype.hasOwnProperty.call(updates, "refundPolicy")) {
      normalizedUpdates.refundPolicy = updates.refundPolicy;
    } else if (Object.prototype.hasOwnProperty.call(updates, "refund_policy")) {
      normalizedUpdates.refundPolicy = updates.refund_policy;
    }

    if (Object.prototype.hasOwnProperty.call(updates, "refundPercentage")) {
      normalizedUpdates.refundPercentage = updates.refundPercentage;
    } else if (
      Object.prototype.hasOwnProperty.call(updates, "refund_percentage")
    ) {
      normalizedUpdates.refundPercentage = updates.refund_percentage;
    }
  }

  const synced = synchronizeCancellationPolicy(
    {
      allowCancellation: Boolean(currentFormData?.cancellation_allowed),
      cancellationDeadline: "",
      refundPolicy: currentFormData?.refund_policy || "",
      refundPercentage: currentFormData?.refund_percentage ?? "",
      organizerPolicyAccepted: true,
    },
    normalizedUpdates,
    lastValidPartialPercentage
  );

  const hasHoursUpdate = Object.prototype.hasOwnProperty.call(
    updates || {},
    "cancellation_deadline_hours"
  );
  let nextHours;
  if (!synced.allowCancellation) {
    nextHours = 0;
  } else if (hasHoursUpdate) {
    const rawHours = updates.cancellation_deadline_hours;
    if (
      rawHours === "" ||
      rawHours === null ||
      rawHours === undefined ||
      (typeof rawHours === "string" && rawHours.trim() === "")
    ) {
      nextHours = "";
    } else {
      const parsed = Number(rawHours);
      nextHours = Number.isNaN(parsed) ? "" : parsed;
    }
  } else if (
    currentFormData?.cancellation_deadline_hours === 0 ||
    currentFormData?.cancellation_deadline_hours === "0"
  ) {
    nextHours = "";
  } else {
    nextHours = currentFormData?.cancellation_deadline_hours ?? "";
  }

  return {
    ...currentFormData,
    hasCancellationData: true,
    cancellation_allowed: synced.allowCancellation,
    cancellation_deadline_hours: nextHours,
    refund_policy: synced.refundPolicy,
    refund_percentage: synced.refundPercentage,
  };
};

export const validateAdminCancellationForm = (formData) => {
  if (!formData?.hasCancellationData) {
    return null;
  }

  if (typeof formData.cancellation_allowed !== "boolean") {
    return "Please select whether ticket cancellation is allowed.";
  }

  const normPolicy = String(formData.refund_policy || "").trim().toUpperCase();
  const rawPct = formData.refund_percentage;
  const hasRawPct =
    rawPct !== undefined &&
    rawPct !== null &&
    !(typeof rawPct === "string" && rawPct.trim() === "");
  const refundPct = hasRawPct ? Number(rawPct) : NaN;

  const rawHours = formData.cancellation_deadline_hours;
  const hasRawHours =
    rawHours !== undefined &&
    rawHours !== null &&
    !(typeof rawHours === "string" && rawHours.trim() === "");
  const hoursNum = hasRawHours ? Number(rawHours) : NaN;

  if (!formData.cancellation_allowed) {
    if (hasRawHours && hoursNum !== 0) {
      return "When cancellation is disabled, cancellation deadline must be 0.";
    }
    if (normPolicy && normPolicy !== "NO_REFUND") {
      return "When cancellation is disabled, refund policy must be No Refund.";
    }
    if (hasRawPct && refundPct !== 0) {
      return "When cancellation is disabled, refund percentage must be 0%.";
    }
    return null;
  }

  if (!hasRawHours || !Number.isInteger(hoursNum) || hoursNum <= 0) {
    return "Cancellation deadline hours must be a whole number greater than 0.";
  }

  return validateEnabledRefundFields(normPolicy, rawPct);
};

export const buildAdminUpdateEventPayload = (
  formData,
  initialFormData,
  { isDraft }
) => {
  const payload = {
    title: String(formData.title || "").trim(),
    description: String(formData.description || "").trim(),
    banner_url: String(formData.banner_url || "").trim(),
    language: formData.language || "",
    age_restriction: parseInt(formData.age_restriction, 10) || 0,
  };

  const init = initialFormData || {};

  const optionalTextFields = [
    ["highlights", formData.highlights, init.highlights],
    ["rules", formData.rules, init.rules],
    ["attendee_information", formData.attendee_information, init.attendee_information],
    ["contact_name", formData.contact_name, init.contact_name],
    ["contact_phone", formData.contact_phone, init.contact_phone],
    ["contact_email", formData.contact_email, init.contact_email],
  ];

  for (const [key, nextRaw, initRaw] of optionalTextFields) {
    const nextVal = String(nextRaw || "").trim();
    const initVal = String(initRaw || "").trim();
    if (nextVal !== initVal) {
      payload[key] = nextVal;
    }
  }

  if (isDraft) {
    if (formData.category_id) {
      payload.category_id = formData.category_id;
    }
    if (formData.event_type) {
      payload.event_type = formData.event_type;
    }
    if (formData.online_url) {
      payload.online_url = formData.online_url;
    }
    if (formData.event_date) {
      const dateObj = new Date(formData.event_date);
      payload.event_date = dateObj.toISOString();
    }
    payload.is_all_day = Boolean(formData.is_all_day);
    if (
      formData.booking_limit_per_user !== "" &&
      formData.booking_limit_per_user !== null &&
      formData.booking_limit_per_user !== undefined
    ) {
      const parsedLimit = parseInt(formData.booking_limit_per_user, 10);
      if (!Number.isNaN(parsedLimit) && parsedLimit > 0) {
        payload.booking_limit_per_user = parsedLimit;
      }
    }

    if (formData.hasCancellationData) {
      const init = initialFormData || {};
      const cancellationChanged =
        !init.hasCancellationData ||
        formData.cancellation_allowed !== init.cancellation_allowed ||
        String(formData.cancellation_deadline_hours ?? "") !==
          String(init.cancellation_deadline_hours ?? "") ||
        String(formData.refund_policy || "").trim().toUpperCase() !==
          String(init.refund_policy || "").trim().toUpperCase() ||
        String(formData.refund_percentage ?? "") !==
          String(init.refund_percentage ?? "");

      if (cancellationChanged) {
        if (!formData.cancellation_allowed) {
          payload.cancellation_allowed = false;
          payload.cancellation_deadline_hours = 0;
          payload.refund_policy = "NO_REFUND";
          payload.refund_percentage = 0;
        } else {
          const normPolicy = String(formData.refund_policy || "")
            .trim()
            .toUpperCase();
          payload.cancellation_allowed = true;
          payload.cancellation_deadline_hours = parseInt(
            formData.cancellation_deadline_hours,
            10
          );
          payload.refund_policy = normPolicy;
          payload.refund_percentage =
            normPolicy === "FULL"
              ? 100
              : normPolicy === "NO_REFUND"
              ? 0
              : parseInt(formData.refund_percentage, 10);
        }
      }
    }
  }

  return payload;
};

export const buildCancellationPayload = (cancellationPolicy) => {
  const allowCancellation = Boolean(cancellationPolicy?.allowCancellation);
  if (!allowCancellation) {
    return {
      cancellation_allowed: false,
      cancellation_deadline_hours: 0,
      refund_policy: "NO_REFUND",
      refund_percentage: 0,
    };
  }

  const normPolicy = String(cancellationPolicy?.refundPolicy || "")
    .trim()
    .toUpperCase();
  const refundPercentage =
    normPolicy === "FULL"
      ? 100
      : normPolicy === "NO_REFUND"
      ? 0
      : Number(cancellationPolicy?.refundPercentage || 0);

  return {
    cancellation_allowed: true,
    cancellation_deadline_hours: parseDeadlineHours(
      cancellationPolicy?.cancellationDeadline
    ),
    refund_policy: normPolicy,
    refund_percentage: refundPercentage,
  };
};

export const isValidEmail = (email) =>
  typeof email === "string" && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim());

export const isValidPhone = (phone) =>
  typeof phone === "string" && /^\+?[0-9\s().-]{7,20}$/.test(phone.trim());

export const parseDeadlineHours = (deadlineStr) => {
  if (typeof deadlineStr === "number" && deadlineStr > 0) return deadlineStr;
  const str = String(deadlineStr || "").trim();
  if (str === "24 hours before event" || str === "24") return 24;
  if (str === "48 hours before event" || str === "48") return 48;
  if (str === "7 days before event" || str === "168") return 168;
  if (str === "14 days before event" || str === "336") return 336;
  const matchHours = str.match(/^(\d+)\s*hours?/i);
  if (matchHours) return Number(matchHours[1]);
  const matchDays = str.match(/^(\d+)\s*days?/i);
  if (matchDays) return Number(matchDays[1]) * 24;
  const parsed = parseInt(str, 10);
  return !Number.isNaN(parsed) && parsed > 0 ? parsed : 48;
};

export const extractEventId = (res) =>
  res?.data?.data?.event?.ID ||
  res?.data?.data?.event?.id ||
  res?.data?.event?.ID ||
  res?.data?.event?.id ||
  res?.data?.data?.ID ||
  res?.data?.data?.id ||
  res?.data?.ID ||
  res?.data?.id ||
  res?.event?.ID ||
  res?.event?.id ||
  res?.ID ||
  res?.id;

export const formatSubmissionErrorMessage = (err, fallbackMsg) => {
  const backendMsg = err?.response?.data?.message || err?.response?.data?.error;
  if (backendMsg === "invalid event data") {
    return "Event submission failed: Some event fields are invalid or incomplete. Please check your event details, venue address, and contact information.";
  }
  return backendMsg || err?.message || fallbackMsg;
};

/**
 * Validates minimum requirements genuinely necessary to create or update an event draft in the database.
 * Does NOT enforce publishing-readiness checks like organizer cancellation policy acceptance or future event date.
 */
export const validateEventForDraft = ({
  basicInformation,
  locationType,
  onlineUrl,
  venue,
  dateTime,
  eventDetails,
  ticketMode,
  ticketTypes,
  seatingConfig,
  ticketSalesSettings,
  isEditMode = false,
}) => {
  const isOnline = isOnlineEvent(locationType);
  const isPhysical = isPhysicalEvent(locationType);
  const isHybrid = isHybridEvent(locationType);

  // 1. Basic Information
  if (!basicInformation?.title?.trim()) {
    return "Event title is required.";
  }
  if (!basicInformation?.categoryId) {
    return "Please select an event category.";
  }
  if (!basicInformation?.description?.trim()) {
    return "Event description is required.";
  }
  if (!isEditMode && !basicInformation?.bannerFile && !basicInformation?.banner) {
    return "Please upload an event banner.";
  }
  if (!basicInformation?.language?.trim()) {
    return "Please specify the event language.";
  }
  const ageRestriction = parseAgeRestriction(basicInformation?.ageRestriction);
  if (!Number.isInteger(ageRestriction) || ageRestriction < 0 || ageRestriction > 99) {
    return "Age restriction must be a valid number between 0 and 99.";
  }

  // 2. Schedule
  if (!dateTime?.eventDate) {
    return "Event date is required.";
  }
  if (!dateTime.isAllDay) {
    if (!dateTime.startTime || !dateTime.endTime) {
      return "Start time and end time are required.";
    }
    if (dateTime.startTime >= dateTime.endTime) {
      return "End time must be later than the start time.";
    }
  }

  // 3. Location
  if (isOnline || isHybrid) {
    if (!onlineUrl?.trim()) {
      return "Online events require a virtual stream or meeting URL.";
    }
    try {
      const parsed = new URL(onlineUrl.trim());
      if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
        return "Online event URL must use http:// or https://.";
      }
    } catch {
      return "Please provide a valid online event URL.";
    }
  }
  if (isPhysical || isHybrid) {
    if (!venue?.name?.trim()) {
      return "Please select a physical venue.";
    }
    if (!venue.address?.trim()) {
      return "Venue address is required.";
    }
    if (!venue.city?.trim()) {
      return "Venue city is required.";
    }
    if (!venue.state?.trim()) {
      return "Venue state is required. Please re-select the venue from Google Places to capture its state.";
    }
    if (!venue.country?.trim()) {
      return "Venue country is required.";
    }
    if (!venue.google_place_id?.trim()) {
      return "Google Place ID is required. Please select an established venue using Google Places.";
    }
    if (
      !Number.isFinite(Number(venue.latitude)) ||
      !Number.isFinite(Number(venue.longitude)) ||
      Number(venue.latitude) < -90 ||
      Number(venue.latitude) > 90 ||
      Number(venue.longitude) < -180 ||
      Number(venue.longitude) > 180
    ) {
      return "Valid venue coordinates are required.";
    }
  }

  // 4. Ticket Sales Settings
  if (!ticketSalesSettings?.salesStartDate || !ticketSalesSettings?.salesEndDate) {
    return "Ticket sales start date and end date are required.";
  }
  if (ticketSalesSettings.salesStartDate > ticketSalesSettings.salesEndDate) {
    return "Ticket sales start date must be before or equal to the end date.";
  }
  if (dateTime.eventDate && ticketSalesSettings.salesEndDate > dateTime.eventDate) {
    return "Ticket sales end date cannot be after the event date.";
  }
  const maxTickets = Number(ticketSalesSettings.maxTicketsPerBooking);
  if (!Number.isInteger(maxTickets) || maxTickets <= 0) {
    return "Maximum tickets per booking must be a positive number.";
  }

  // 5. Ticket Configuration
  if (!isOnline && ticketMode === TICKET_MODES.SEATED) {
    const categories = seatingConfig?.categories || [];
    if (categories.length === 0) {
      return "Reserved seating requires at least one seating category.";
    }
    for (const cat of categories) {
      const price = Number(String(cat.price ?? "").replace(/[₹,\s]/g, ""));
      if (Number.isNaN(price) || price < 0) {
        return `Category "${cat.name}" has an invalid price.`;
      }
      if (!cat.rows || cat.rows.length === 0) {
        return `Category "${cat.name}" must contain at least one row.`;
      }
    }
  } else {
    if (!ticketTypes || ticketTypes.length === 0) {
      return "Please create at least one ticket tier.";
    }
    for (const ticket of ticketTypes) {
      if (!ticket.name?.trim()) {
        return "All ticket tiers must have a name.";
      }
      const price = Number(ticket.price);
      if (Number.isNaN(price) || price < 0) {
        return `Ticket tier "${ticket.name}" must have a non-negative price.`;
      }
      const capacity = Number(ticket.capacity);
      if (!Number.isInteger(capacity) || capacity <= 0) {
        return `Ticket tier "${ticket.name}" capacity must be a positive number.`;
      }
    }
  }

  // 6. Cancellation Policy
  const cancellationError = validateCancellationPolicy(
    eventDetails?.cancellationPolicy
  );
  if (cancellationError) {
    return cancellationError;
  }

  // 6b. Rules & Attendee Information (Optional)
  const rulesError = validateEventRules(eventDetails?.rules);
  if (rulesError) {
    return rulesError;
  }

  const attendeeInfoError = validateAttendeeInformation(
    eventDetails?.attendeeInformation
  );
  if (attendeeInfoError) {
    return attendeeInfoError;
  }

  // 7. Contact Information (Optional, but must be complete if any field is provided)
  const contact = eventDetails?.contactInformation || {};
  const contactName = contact.name?.trim() || "";
  const contactPhone = contact.phone?.trim() || "";
  const contactEmail = contact.email?.trim() || "";
  const hasAnyContact = contactName !== "" || contactPhone !== "" || contactEmail !== "";

  if (hasAnyContact) {
    if (!contactName) {
      return "Contact name is required when contact details are provided.";
    }
    if (contactName.length > 100) {
      return "Contact name cannot exceed 100 characters.";
    }
    if (!contactPhone) {
      return "Contact phone number is required when contact details are provided.";
    }
    if (contactPhone.length > 20 || !isValidPhone(contactPhone)) {
      return "Please provide a valid organizer contact phone number.";
    }
    if (!contactEmail) {
      return "Contact email is required when contact details are provided.";
    }
    if (contactEmail.length > 255 || !isValidEmail(contactEmail)) {
      return "Please provide a valid organizer contact email address.";
    }
  }

  return null;
};

/**
 * Validates publishing-readiness requirements in addition to draft validity.
 */
export const validateEventForPublish = (args) => {
  const draftError = validateEventForDraft(args);
  if (draftError) {
    return draftError;
  }

  const { dateTime, eventDetails } = args;

  // 1. Publishing readiness: Event date must not be in the past
  if (dateTime?.eventDate) {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const eventDateObj = new Date(dateTime.eventDate + "T00:00:00");
    if (eventDateObj < today) {
      return "Event date cannot be in the past.";
    }
  }

  // 2. Publishing readiness: Acceptance of organizer cancellation policy
  const cancellationPolicy = eventDetails?.cancellationPolicy;
  if (cancellationPolicy?.organizerPolicyAccepted !== true) {
    return "You must accept the organizer cancellation policy before publishing.";
  }

  // 3. Publishing readiness: Visibility
  if (!VALID_VISIBILITIES.includes(eventDetails?.visibility)) {
    return "Please select a valid event visibility.";
  }

  return null;
};
