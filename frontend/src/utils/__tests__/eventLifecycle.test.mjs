import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  getPublicationStatus,
  getLifecycleStatus,
  getEffectiveEventStatus,
  canScanEventTickets,
  canCancelEvent,
  getScanDisabledReason,
  resolveScheduleLifecycleFallback,
  resolveLifecycleFallback,
  isEventCompleted,
  getSalesWindowState,
  getSalesStatus,
  resolveSalesWindowFlags,
} from "../eventLifecycle.js";

describe("eventLifecycle helpers", () => {
  it("separates publication status and derived lifecycle status", () => {
    const completedPublished = {
      ID: "evt-1",
      Status: "PUBLISHED",
      LifecycleStatus: "COMPLETED",
    };

    assert.equal(getPublicationStatus(completedPublished), "PUBLISHED");
    assert.equal(getLifecycleStatus(completedPublished), "COMPLETED");
    assert.equal(getEffectiveEventStatus(completedPublished), "COMPLETED");
    assert.equal(canScanEventTickets(completedPublished), false);
    assert.equal(canCancelEvent(completedPublished), false);
    assert.match(getScanDisabledReason(completedPublished), /completed/i);
  });

  it("allows scan and cancel only for UPCOMING and ONGOING published events", () => {
    const upcoming = { Status: "PUBLISHED", LifecycleStatus: "UPCOMING" };
    const ongoing = { status: "PUBLISHED", lifecycle_status: "ONGOING" };

    assert.equal(getEffectiveEventStatus(upcoming), "UPCOMING");
    assert.equal(canScanEventTickets(upcoming), true);
    assert.equal(canCancelEvent(upcoming), true);

    assert.equal(getEffectiveEventStatus(ongoing), "ONGOING");
    assert.equal(canScanEventTickets(ongoing), true);
    assert.equal(canCancelEvent(ongoing), true);
  });

  it("blocks scanning and cancelling for DRAFT, CANCELLED, and invalid-schedule PUBLISHED events", () => {
    const draft = { Status: "DRAFT", LifecycleStatus: "" };
    const cancelled = { Status: "CANCELLED", LifecycleStatus: "CANCELLED" };
    const invalidPublished = { Status: "PUBLISHED", LifecycleStatus: "" };

    assert.equal(getEffectiveEventStatus(draft), "DRAFT");
    assert.equal(canScanEventTickets(draft), false);
    assert.equal(canCancelEvent(draft), false);

    assert.equal(getEffectiveEventStatus(cancelled), "CANCELLED");
    assert.equal(canScanEventTickets(cancelled), false);
    assert.equal(canCancelEvent(cancelled), false);

    assert.equal(getEffectiveEventStatus(invalidPublished), "PUBLISHED");
    assert.equal(canScanEventTickets(invalidPublished), false);
    assert.equal(canCancelEvent(invalidPublished), false);
  });

  it("reads lifecycle_status from AdminEventDetails wrapper when inner event omits it", () => {
    const details = {
      event: { id: "evt-2", status: "PUBLISHED" },
      lifecycle_status: "COMPLETED",
    };

    assert.equal(getEffectiveEventStatus(details.event, details), "COMPLETED");
    assert.equal(canCancelEvent(details.event, details), false);
  });

  it("trusts backend lifecycle_status over schedule on customer event completion check", () => {
    const backendCompleted = {
      status: "PUBLISHED",
      lifecycle_status: "COMPLETED",
      schedule: {
        event_date: "2099-12-31",
        is_all_day: true,
      },
    };
    const backendUpcoming = {
      status: "PUBLISHED",
      lifecycle_status: "UPCOMING",
      schedule: {
        event_date: "2000-01-01",
        is_all_day: true,
      },
    };

    assert.equal(isEventCompleted(backendCompleted), true);
    assert.equal(isEventCompleted(backendUpcoming), false);
  });

  it("uses IST single-day fallback without overnight rollover when lifecycle_status is omitted", () => {
    // 2026-11-30T19:00:00Z == 2026-12-01 00:30:00 IST -> 2026-11-30 all-day event is COMPLETED
    const istMidnightCrossed = new Date("2026-11-30T19:00:00Z");
    const pastAllDay = {
      status: "PUBLISHED",
      schedule: { event_date: "2026-11-30", is_all_day: true },
    };
    assert.equal(isEventCompleted(pastAllDay, null, istMidnightCrossed), true);
    assert.equal(resolveLifecycleFallback("PUBLISHED", pastAllDay.schedule, istMidnightCrossed), "COMPLETED");

    // Same instant in IST for 2026-12-01 09:00-18:00 timed event -> UPCOMING
    const timedSchedule = {
      event_date: "2026-12-01",
      start_time: "09:00:00",
      end_time: "18:00:00",
      is_all_day: false,
    };
    assert.equal(resolveScheduleLifecycleFallback(timedSchedule, istMidnightCrossed), "UPCOMING");
    assert.equal(
      resolveScheduleLifecycleFallback(timedSchedule, new Date("2026-12-01T12:30:00Z")), // 18:00:00 IST exact end
      "COMPLETED"
    );

    // Invalid overnight schedule does not roll over or silently resolve
    const invalidOvernight = {
      event_date: "2026-12-01",
      start_time: "22:00:00",
      end_time: "02:00:00",
      is_all_day: false,
    };
    assert.equal(resolveScheduleLifecycleFallback(invalidOvernight, istMidnightCrossed), "");
  });

  it("evaluates sales window boundaries using target timezone without browser-local date shift", () => {
    const setting = {
      sales_start_date: "2026-12-01T00:00:00Z",
      sales_end_date: "2026-12-01T00:00:00Z",
    };

    // 2026-11-30T18:29:59Z == 2026-11-30 23:59:59 IST -> sales upcoming in IST
    assert.deepEqual(getSalesWindowState(setting, new Date("2026-11-30T18:29:59Z"), "Asia/Kolkata"), {
      isSalesUpcoming: true,
      isSalesClosed: false,
    });

    // 2026-11-30T18:30:00Z == 2026-12-01 00:00:00 IST -> sales open in IST, still upcoming in UTC
    assert.deepEqual(getSalesWindowState(setting, new Date("2026-11-30T18:30:00Z"), "Asia/Kolkata"), {
      isSalesUpcoming: false,
      isSalesClosed: false,
    });
    assert.deepEqual(getSalesWindowState(setting, new Date("2026-11-30T18:30:00Z"), "UTC"), {
      isSalesUpcoming: true,
      isSalesClosed: false,
    });

    // 2026-12-01T18:29:59Z == 2026-12-01 23:59:59 IST -> still open (no 23:59:59.999 cutoff issue)
    assert.deepEqual(getSalesWindowState(setting, new Date("2026-12-01T18:29:59.999Z"), "Asia/Kolkata"), {
      isSalesUpcoming: false,
      isSalesClosed: false,
    });

    // 2026-12-01T18:30:00Z == 2026-12-02 00:00:00 IST -> exclusive end reached, sales closed
    assert.deepEqual(getSalesWindowState(setting, new Date("2026-12-01T18:30:00Z"), "Asia/Kolkata"), {
      isSalesUpcoming: false,
      isSalesClosed: true,
    });
  });

  it("consumes backend sales_status authoritatively when provided", () => {
    const settingOpenInIST = {
      sales_start_date: "2026-12-01T00:00:00Z",
      sales_end_date: "2026-12-30T00:00:00Z",
    };

    const upcomingFromBackend = { sales_status: "UPCOMING", setting: settingOpenInIST };
    assert.equal(getSalesStatus(upcomingFromBackend), "UPCOMING");
    assert.deepEqual(resolveSalesWindowFlags(upcomingFromBackend, new Date("2026-12-10T10:00:00Z")), {
      isSalesUpcoming: true,
      isSalesClosed: false,
    });

    const closedFromBackend = { sales_status: "CLOSED", setting: settingOpenInIST };
    assert.deepEqual(resolveSalesWindowFlags(closedFromBackend, new Date("2026-12-10T10:00:00Z")), {
      isSalesUpcoming: false,
      isSalesClosed: true,
    });

    const openFromBackend = { sales_status: "OPEN", setting: { sales_end_date: "2000-01-01T00:00:00Z" } };
    assert.deepEqual(resolveSalesWindowFlags(openFromBackend, new Date("2026-12-10T10:00:00Z")), {
      isSalesUpcoming: false,
      isSalesClosed: false,
    });
  });
});
