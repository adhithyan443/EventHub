import apiClient from "./client.js";
import {
  buildReportQueryParams,
  downloadReportCsvFromBlob,
} from "../utils/reports.js";

export const getAdminRevenueReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: true });
  const response = await client.get("/admin/reports/revenue", { params });
  return response.data;
};

export const exportAdminRevenueReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: true,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/admin/reports/revenue/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "admin-revenue-report.csv",
  });
};

export const getAdminBookingsReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: true });
  const response = await client.get("/admin/reports/bookings", { params });
  return response.data;
};

export const exportAdminBookingsReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: true,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/admin/reports/bookings/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "admin-booking-report.csv",
  });
};

export const getAdminRefundsReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: true });
  const response = await client.get("/admin/reports/refunds", { params });
  return response.data;
};

export const exportAdminRefundsReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: true,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/admin/reports/refunds/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "admin-refund-report.csv",
  });
};

export const getAdminEventsReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: true });
  const response = await client.get("/admin/reports/events", { params });
  return response.data;
};

export const exportAdminEventsReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: true,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/admin/reports/events/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "admin-event-performance-report.csv",
  });
};
