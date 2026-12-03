import apiClient from "./client";

/**
 * Retrieves bookings belonging to the authenticated customer with optional pagination & filtering.
 * @param {object} [params] - Query parameters (page, limit, status, search, sort_by)
 * @returns {Promise<{ data: Array, meta?: object, pagination?: object }>}
 */
export const getMyBookings = async (params = {}) => {
  const response = await apiClient.get("/bookings", { params });
  return response.data;
};

/**
 * Retrieves a single booking with its associated items for the authenticated customer.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ data: object }>}
 */
export const getBookingById = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const response = await apiClient.get(`/bookings/${bookingId}`);
  return response.data;
};

/**
 * Retrieves confirmed online/hybrid meeting link for the authenticated booking owner.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ data: { booking_id: string, event_id: string, event_type: string, online_url: string } }>}
 */
export const getBookingMeetingAccess = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const response = await apiClient.get(`/bookings/${bookingId}/meeting-link`);
  return response.data;
};

/**
 * Retrieves the authoritative QR code image blob for a booking.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<Blob>}
 */
export const getBookingQrBlob = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const response = await apiClient.get(`/bookings/${bookingId}/qr`, {
    responseType: "blob",
  });
  return response.data;
};

/**
 * Downloads the booking PDF ticket pass for the authenticated customer.
 * Extracts the filename from content-disposition header and triggers browser download.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ filename: string }>}
 */
export const downloadBookingPdf = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required to download booking PDF.");
  }

  try {
    const response = await apiClient.get(`/bookings/${bookingId}/download`, {
      responseType: "blob",
    });

    let filename = `booking-${bookingId}.pdf`;
    const disposition = response.headers?.["content-disposition"];
    if (disposition) {
      const match = disposition.match(/filename=["']?([^"';]+)["']?/i);
      if (match && match[1]) {
        filename = match[1];
      }
    }

    const blob = new Blob([response.data], { type: "application/pdf" });
    const downloadUrl = window.URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = downloadUrl;
    link.setAttribute("download", filename);
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.URL.revokeObjectURL(downloadUrl);

    return { filename };
  } catch (err) {
    if (err.response?.data instanceof Blob) {
      try {
        const text = await err.response.data.text();
        const parsed = JSON.parse(text);
        if (parsed?.error || parsed?.message) {
          err.message = parsed.error || parsed.message;
        }
      } catch {
        // Fallback to generic message
      }
    }
    throw err;
  }
};

/**
 * Cancels an entire booking or selected individual tickets and initiates refund processing if eligible.
 * @param {string} bookingId - UUID of the booking
 * @param {string[]} [ticketIds=[]] - Optional list of ticket UUIDs for individual-ticket cancellation
 * @returns {Promise<{ message: string, data: object }>}
 */
export const cancelBooking = async (bookingId, ticketIds = []) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const normalizedIds = Array.isArray(ticketIds)
    ? ticketIds.map((id) => String(id || "").trim()).filter(Boolean)
    : [];

  const payload = normalizedIds.length > 0 ? { ticket_ids: normalizedIds } : undefined;
  const response = await apiClient.post(`/bookings/${bookingId}/cancel`, payload);
  return response.data;
};

/**
 * Retrieves authoritative refund records belonging to an authenticated customer's booking.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ data: Array<object> }>}
 */
export const getBookingRefunds = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const response = await apiClient.get(`/bookings/${bookingId}/refunds`);
  return response.data;
};

/**
 * Retries a failed or pending refund for an authenticated customer's booking.
 * @param {string} bookingId - UUID of the booking
 * @param {string} refundId - UUID of the refund record
 * @returns {Promise<{ message: string, data: object }>}
 */
export const retryBookingRefund = async (bookingId, refundId) => {
  if (!bookingId || !refundId) {
    throw new Error("Booking ID and refund ID are required.");
  }

  const response = await apiClient.post(`/bookings/${bookingId}/refunds/${refundId}/retry`);
  return response.data;
};

/**
 * Retrieves the booking receipt summary for the authenticated customer.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ success: boolean, data: object }>}
 */
export const getBookingInvoice = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required.");
  }

  const response = await apiClient.get(`/bookings/${bookingId}/invoice`);
  return response.data;
};

/**
 * Downloads the booking receipt PDF for the authenticated customer.
 * Extracts the filename from content-disposition header and triggers browser download.
 * @param {string} bookingId - UUID of the booking
 * @returns {Promise<{ filename: string }>}
 */
export const downloadBookingInvoicePdf = async (bookingId) => {
  if (!bookingId) {
    throw new Error("Booking ID is required to download receipt PDF.");
  }

  try {
    const response = await apiClient.get(`/bookings/${bookingId}/invoice/download`, {
      responseType: "blob",
    });

    let filename = `receipt-${bookingId}.pdf`;
    const disposition = response.headers?.["content-disposition"];
    if (disposition) {
      const match = disposition.match(/filename=["']?([^"';]+)["']?/i);
      if (match && match[1]) {
        filename = match[1];
      }
    }

    const blob = new Blob([response.data], { type: "application/pdf" });
    const downloadUrl = window.URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = downloadUrl;
    link.setAttribute("download", filename);
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.URL.revokeObjectURL(downloadUrl);

    return { filename };
  } catch (err) {
    if (err.response?.data instanceof Blob) {
      try {
        const text = await err.response.data.text();
        const parsed = JSON.parse(text);
        if (parsed?.error || parsed?.message) {
          err.message = parsed.error || parsed.message;
        }
      } catch {
        // Fallback to generic message
      }
    }
    throw err;
  }
};
