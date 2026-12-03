import { describe, it } from "node:test";
import assert from "node:assert/strict";

import {
  getAdminBookingsReport,
  getAdminEventsReport,
  getAdminRefundsReport,
  getAdminRevenueReport,
} from "../adminReportApi.js";
import {
  getOrganizerAttendeesReport,
  getOrganizerBookingsReport,
  getOrganizerEventsReport,
  getOrganizerRevenueReport,
} from "../organizerReportApi.js";

function createMockClient(responseData = { success: true, data: {} }) {
  const calls = [];
  const client = {
    async get(url, config) {
      calls.push({ url, config });
      return { data: responseData };
    },
  };
  return { client, calls };
}

describe("adminReportApi request contracts", () => {
  it("requests all four admin report endpoints with sanitized filters", async () => {
    const { client, calls } = createMockClient({
      success: true,
      data: { total_records: 3 },
    });

    const filters = {
      startDate: "2026-12-01",
      endDate: "2026-12-15",
      organizerId: "org-1",
      eventId: "evt-1",
      paymentStatus: "success",
      bookingStatus: "confirmed",
      refundStatus: "completed",
      category: "Music",
      city: "Mumbai",
      status: "upcoming",
      search: "summit",
      page: 2,
      limit: 25,
    };

    await getAdminRevenueReport(filters, client);
    await getAdminBookingsReport(filters, client);
    await getAdminRefundsReport(filters, client);
    await getAdminEventsReport(filters, client);

    assert.equal(calls.length, 4);
    assert.equal(calls[0].url, "/admin/reports/revenue");
    assert.equal(calls[0].config.params.organizerId, "org-1");
    assert.equal(calls[1].url, "/admin/reports/bookings");
    assert.equal(calls[1].config.params.bookingStatus, "CONFIRMED");
    assert.equal(calls[2].url, "/admin/reports/refunds");
    assert.equal(calls[2].config.params.refundStatus, "COMPLETED");
    assert.equal(calls[3].url, "/admin/reports/events");
    assert.equal(calls[3].config.params.city, "Mumbai");
  });
});

describe("organizerReportApi request contracts & tenant isolation", () => {
  it("never forwards organizerId and hits the organizer report endpoints", async () => {
    const { client, calls } = createMockClient({
      success: true,
      data: { summary: {}, total_records: 0 },
    });

    const filters = {
      organizerId: "malicious-org-override",
      eventId: "evt-9",
      checkInStatus: "used",
      search: "alice",
      page: 1,
      limit: 10,
    };

    await getOrganizerRevenueReport(filters, client);
    await getOrganizerEventsReport(filters, client);
    await getOrganizerBookingsReport(filters, client);
    await getOrganizerAttendeesReport(filters, client);

    assert.equal(calls.length, 4);
    assert.deepEqual(
      calls.map((c) => c.url),
      [
        "/organizers/reports/revenue",
        "/organizers/reports/events",
        "/organizers/reports/bookings",
        "/organizers/reports/attendees",
      ]
    );
    for (const c of calls) {
      assert.equal(c.config.params.organizerId, undefined);
      assert.equal(c.config.params.eventId, "evt-9");
    }
    assert.equal(calls[3].config.params.checkInStatus, "USED");
  });
});
