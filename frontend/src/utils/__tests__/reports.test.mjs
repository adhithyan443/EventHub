import { describe, it } from "node:test";
import assert from "node:assert/strict";

import {
  buildReportQueryParams,
  extractFilenameFromDisposition,
  formatCount,
  formatOccupancy,
  getReportDateRange,
  getReportStatusBadgeClass,
  normalizeEntityOptions,
  sanitizeCsvCell,
  unwrapReportData,
} from "../reports.js";

describe("report query serialization & tenant parameter hygiene", () => {
  it("strips ALL/empty values and omits organizerId unless explicitly allowed", () => {
    const organizerParams = buildReportQueryParams(
      {
        organizerId: "spoof-org-uuid",
        eventId: "event-123",
        paymentStatus: "all",
        bookingStatus: " confirmed ",
        search: "  summit ",
        page: 2,
        limit: 25,
      },
      { allowOrganizer: false }
    );

    assert.equal(organizerParams.organizerId, undefined);
    assert.equal(organizerParams.eventId, "event-123");
    assert.equal(organizerParams.paymentStatus, undefined);
    assert.equal(organizerParams.bookingStatus, "CONFIRMED");
    assert.equal(organizerParams.search, "summit");
    assert.equal(organizerParams.page, 2);
    assert.equal(organizerParams.limit, 25);

    const adminParams = buildReportQueryParams(
      {
        organizerId: "org-999",
        refundStatus: "success",
        page: 1,
        limit: 50,
      },
      { allowOrganizer: true, includePagination: false }
    );
    assert.equal(adminParams.organizerId, "org-999");
    assert.equal(adminParams.refundStatus, "SUCCESS");
    assert.equal(adminParams.page, undefined);
    assert.equal(adminParams.limit, undefined);
  });

  it("computes local calendar date ranges cleanly", () => {
    const refDate = new Date(2026, 11, 15, 14, 30, 0);
    assert.deepEqual(getReportDateRange("TODAY", refDate), {
      startDate: "2026-12-15",
      endDate: "2026-12-15",
    });
    assert.deepEqual(getReportDateRange("THIS_MONTH", refDate), {
      startDate: "2026-12-01",
      endDate: "2026-12-15",
    });
    assert.deepEqual(getReportDateRange("ALL", refDate), {
      startDate: "",
      endDate: "",
    });
  });
});

describe("report formatting, option normalization & CSV safety", () => {
  it("neutralizes spreadsheet formula injection including leading-space payloads", () => {
    assert.equal(sanitizeCsvCell("=SUM(A1:B2)"), "'=SUM(A1:B2)");
    assert.equal(sanitizeCsvCell("  +CMD('calc')"), "'  +CMD('calc')");
    assert.equal(sanitizeCsvCell("-1+1"), "'-1+1");
    assert.equal(sanitizeCsvCell("@mention"), "'@mention");
    assert.equal(sanitizeCsvCell("\t=1"), "'\t=1");
    assert.equal(sanitizeCsvCell("Normal Event Title"), "Normal Event Title");
    assert.equal(sanitizeCsvCell(""), "");
  });

  it("sanitizes Content-Disposition filenames safely", () => {
    assert.equal(
      extractFilenameFromDisposition('attachment; filename="admin-revenue-20261202.csv"', "fallback.csv"),
      "admin-revenue-20261202.csv"
    );
    assert.equal(
      extractFilenameFromDisposition('attachment; filename="../../evil:name?.csv"', "fallback.csv"),
      "....evilname.csv"
    );
    assert.equal(
      extractFilenameFromDisposition("", "fallback.csv"),
      "fallback.csv"
    );
  });

  it("formats occupancy, counts, status badges, and entity lookups", () => {
    assert.equal(formatOccupancy(null), "—");
    assert.equal(formatOccupancy("72.56"), "72.6%");
    assert.equal(formatCount(12500), "12,500");
    assert.ok(getReportStatusBadgeClass("SUCCESS").includes("emerald"));
    assert.ok(getReportStatusBadgeClass("REFUND_REQUIRED").includes("rose"));
    assert.deepEqual(unwrapReportData({ success: true, data: { total_records: 5 } }), {
      total_records: 5,
    });

    const opts = normalizeEntityOptions(
      { data: { events: [{ id: "e1", title: "DevFest" }, { title: "missing id" }] } },
      "events",
      ["id"],
      ["title"],
      "Untitled"
    );
    assert.deepEqual(opts, [{ value: "e1", label: "DevFest" }]);
  });
});
