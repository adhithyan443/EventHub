import apiClient from "./client.js";
import {
  buildReportQueryParams,
  downloadReportCsvFromBlob,
} from "../utils/reports.js";

export const getOrganizerRevenueReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: false });
  const response = await client.get("/organizers/reports/revenue", { params });
  return response.data;
};

export const exportOrganizerRevenueReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: false,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/organizers/reports/revenue/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "organizer-revenue-report.csv",
  });
};

export const getOrganizerEventsReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: false });
  const response = await client.get("/organizers/reports/events", { params });
  return response.data;
};

export const exportOrganizerEventsReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: false,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/organizers/reports/events/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "organizer-event-performance-report.csv",
  });
};

export const getOrganizerBookingsReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: false });
  const response = await client.get("/organizers/reports/bookings", { params });
  return response.data;
};

export const exportOrganizerBookingsReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: false,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/organizers/reports/bookings/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "organizer-booking-report.csv",
  });
};

export const getOrganizerAttendeesReport = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, { allowOrganizer: false });
  const response = await client.get("/organizers/reports/attendees", { params });
  return response.data;
};

export const exportOrganizerAttendeesReportCsv = async (options = {}, client = apiClient) => {
  const params = buildReportQueryParams(options, {
    allowOrganizer: false,
    includePagination: false,
  });
  return downloadReportCsvFromBlob({
    requestFn: () =>
      client.get("/organizers/reports/attendees/export", {
        params,
        responseType: "blob",
      }),
    fallbackFilename: "organizer-attendee-report.csv",
  });
};
