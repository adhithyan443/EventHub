import { useState, useEffect } from "react";
import {
  updateAdminEvent,
  getCategories,
  getAdminEventById,
} from "../../api/adminEventApi";
import {
  MAX_RULES_LENGTH,
  buildAdminEventInitialFormData,
  buildAdminUpdateEventPayload,
  isValidPartialRefundPercentage,
  synchronizeAdminCancellationFields,
  validateAdminCancellationForm,
  validateAttendeeInformation,
  validateEventRules,
} from "../../utils/eventValidation";
import notify from "../../utils/toast";

export default function EditEventModal({
  event,
  isOpen,
  onClose,
  onSuccess,
}) {
  const [categories, setCategories] = useState([]);
  const [submitting, setSubmitting] = useState(false);
  const [loadingDetails, setLoadingDetails] = useState(false);
  const [error, setError] = useState("");

  const isPublished = event?.status?.toUpperCase() === "PUBLISHED";
  const isDraft = event?.status?.toUpperCase() === "DRAFT";

  // Form State initialized strictly from actual event data (no fake cancellation defaults)
  const [initialFormData, setInitialFormData] = useState(() =>
    buildAdminEventInitialFormData(event)
  );
  const [formData, setFormData] = useState(() =>
    buildAdminEventInitialFormData(event)
  );
  const [lastValidPartialPct, setLastValidPartialPct] = useState(() =>
    initialFormData.refund_policy === "PARTIAL" &&
    isValidPartialRefundPercentage(initialFormData.refund_percentage)
      ? Number(initialFormData.refund_percentage)
      : null
  );
  const [prevEventId, setPrevEventId] = useState(event?.id);

  // Sync state when event prop changes without calling setState inside an effect
  if (event?.id !== prevEventId) {
    const nextInitial = buildAdminEventInitialFormData(event);
    setPrevEventId(event?.id);
    setInitialFormData(nextInitial);
    setFormData(nextInitial);
    setLastValidPartialPct(
      nextInitial.refund_policy === "PARTIAL" &&
        isValidPartialRefundPercentage(nextInitial.refund_percentage)
        ? Number(nextInitial.refund_percentage)
        : null
    );
    setError("");
  }

  useEffect(() => {
    let cancelled = false;

    getCategories()
      .then((res) => {
        if (cancelled) return;
        const list = Array.isArray(res?.data?.categories)
          ? res.data.categories
          : Array.isArray(res?.data)
          ? res.data
          : Array.isArray(res)
          ? res
          : [];
        setCategories(list);
      })
      .catch((err) => {
        if (cancelled) return;
        console.error("Failed to load categories:", err);
        setCategories([]);
      });

    return () => {
      cancelled = true;
    };
  }, []);

  // Hydrate full event details (cancellation, setting, descriptive notes, contact) when opened from list/drawer summary
  useEffect(() => {
    if (!isOpen || !event?.id) return;

    const hasCancellationOnProp =
      Boolean(event?.cancellation || event?.Cancellation) ||
      event?.cancellation_allowed !== undefined ||
      event?.CancellationAllowed !== undefined;
    const hasDescriptiveOnProp =
      event?.Rules !== undefined ||
      event?.rules !== undefined ||
      event?.AttendeeInformation !== undefined ||
      event?.attendee_information !== undefined;

    if (hasCancellationOnProp && hasDescriptiveOnProp) return;

    let cancelled = false;

    async function loadDetails() {
      setLoadingDetails(true);
      try {
        const res = await getAdminEventById(event.id);
        if (cancelled || !res?.data) return;
        const hydrated = buildAdminEventInitialFormData(event, res.data);
        setInitialFormData(hydrated);
        setFormData(hydrated);
        setLastValidPartialPct(
          hydrated.refund_policy === "PARTIAL" &&
            isValidPartialRefundPercentage(hydrated.refund_percentage)
            ? Number(hydrated.refund_percentage)
            : null
        );
      } catch (err) {
        if (!cancelled) {
          console.error("Failed to load full admin event details:", err);
        }
      } finally {
        if (!cancelled) {
          setLoadingDetails(false);
        }
      }
    }

    loadDetails();

    return () => {
      cancelled = true;
    };
  }, [isOpen, event]);

  if (!isOpen || !event) return null;

  const handleChange = (e) => {
    const { name, value, type, checked } = e.target;
    setError("");
    setFormData((prev) => ({
      ...prev,
      [name]: type === "checkbox" ? checked : value,
    }));
  };

  const handleCancellationChange = (updates) => {
    setError("");
    const currentValidPartial =
      formData.refund_policy === "PARTIAL" &&
      isValidPartialRefundPercentage(formData.refund_percentage)
        ? Number(formData.refund_percentage)
        : lastValidPartialPct;

    const next = synchronizeAdminCancellationFields(
      formData,
      updates,
      currentValidPartial
    );

    const hasExplicitPct =
      Object.prototype.hasOwnProperty.call(updates || {}, "refundPercentage") ||
      Object.prototype.hasOwnProperty.call(updates || {}, "refund_percentage");
    if (next.cancellation_allowed && next.refund_policy === "PARTIAL") {
      if (isValidPartialRefundPercentage(next.refund_percentage)) {
        setLastValidPartialPct(Number(next.refund_percentage));
      } else if (hasExplicitPct) {
        setLastValidPartialPct(null);
      }
    }

    setFormData(next);
  };

  const cancellationChanged =
    formData.hasCancellationData &&
    (formData.cancellation_allowed !== initialFormData.cancellation_allowed ||
      String(formData.cancellation_deadline_hours ?? "") !==
        String(initialFormData.cancellation_deadline_hours ?? "") ||
      String(formData.refund_policy || "").trim().toUpperCase() !==
        String(initialFormData.refund_policy || "").trim().toUpperCase() ||
      String(formData.refund_percentage ?? "") !==
        String(initialFormData.refund_percentage ?? ""));

  const cancellationValidationError =
    isDraft && cancellationChanged
      ? validateAdminCancellationForm(formData)
      : null;

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!formData.title.trim()) {
      setError("Event title is required");
      return;
    }

    const rulesErr = validateEventRules(formData.rules);
    if (rulesErr) {
      setError(rulesErr);
      return;
    }

    const attendeeInfoErr = validateAttendeeInformation(
      formData.attendee_information
    );
    if (attendeeInfoErr) {
      setError(attendeeInfoErr);
      return;
    }

    if (isDraft && cancellationChanged) {
      const cErr = validateAdminCancellationForm(formData);
      if (cErr) {
        setError(cErr);
        return;
      }
    }

    try {
      setSubmitting(true);
      setError("");

      const payload = buildAdminUpdateEventPayload(formData, initialFormData, {
        isDraft,
      });

      const res = await updateAdminEvent(event.id, payload);
      notify.success("Event updated successfully");
      if (onSuccess) {
        onSuccess(res?.data || res);
      }
      onClose();
    } catch (err) {
      console.error("Failed to update event:", err);
      const msg = err.response?.data?.message || err.message || "Failed to update event.";
      setError(msg);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/50 backdrop-blur-[2px] animate-in fade-in duration-200">
      <div className="bg-white rounded-2xl shadow-2xl border border-[#dce2f7] w-full max-w-2xl max-h-[90vh] flex flex-col overflow-hidden">
        {/* Modal Header */}
        <div className="p-5 border-b border-[#dce2f7] flex items-center justify-between bg-[#f9f9ff] shrink-0">
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-base font-bold text-[#141b2b]">
                Edit Event
              </h2>
              <span className={`text-[10px] font-bold px-2 py-0.5 rounded-full ${
                isPublished
                  ? "bg-[#dcfce7] text-[#15803d] border border-[#bbf7d0]"
                  : "bg-[#fef9c3] text-[#854d0e] border border-[#fef08a]"
              }`}>
                {event.status}
              </span>
            </div>
            <p className="text-xs text-[#3d4947]">
              {isPublished
                ? "Published event: descriptive metadata only (structural fields locked to preserve customer bookings)."
                : "Draft event: full editing mode."}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="w-8 h-8 rounded-full flex items-center justify-center text-[#3d4947] hover:bg-[#eef0fb] transition-colors cursor-pointer shrink-0"
          >
            ✕
          </button>
        </div>

        {/* Modal Body */}
        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-5 space-y-4">
          {error && (
            <div className="rounded-lg bg-[#fff5f4] border border-[#ffdad6] text-[#ba1a1a] p-3 text-xs font-medium">
              {error}
            </div>
          )}

          {/* Descriptive Metadata Fields (Always Editable) */}
          <div className="space-y-3">
            <div>
              <label className="block text-xs font-bold text-[#141b2b] mb-1">
                Event Title *
              </label>
              <input
                type="text"
                name="title"
                value={formData.title}
                onChange={handleChange}
                required
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                placeholder="Enter event title"
              />
            </div>

            <div>
              <label className="block text-xs font-bold text-[#141b2b] mb-1">
                Description
              </label>
              <textarea
                name="description"
                rows="4"
                value={formData.description}
                onChange={handleChange}
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                placeholder="Detailed event description"
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-bold text-[#141b2b] mb-1">
                  Language
                </label>
                <input
                  type="text"
                  name="language"
                  value={formData.language}
                  onChange={handleChange}
                  className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                />
              </div>

              <div>
                <label className="block text-xs font-bold text-[#141b2b] mb-1">
                  Age Restriction (years)
                </label>
                <input
                  type="number"
                  name="age_restriction"
                  min="0"
                  max="100"
                  value={formData.age_restriction}
                  onChange={handleChange}
                  className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                />
              </div>
            </div>

            <div>
              <label className="block text-xs font-bold text-[#141b2b] mb-1">
                Banner URL
              </label>
              <input
                type="text"
                name="banner_url"
                value={formData.banner_url}
                onChange={handleChange}
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                placeholder="S3 object key or URL"
              />
            </div>

            <div>
              <label className="block text-xs font-bold text-[#141b2b] mb-1">
                Highlights (one per line)
              </label>
              <textarea
                name="highlights"
                rows="2"
                value={formData.highlights}
                onChange={handleChange}
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
              />
            </div>

            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block text-xs font-bold text-[#141b2b]">
                  Rules & Guidelines
                </label>
                <span className="text-[11px] text-[#565e74]">
                  {(formData.rules?.length || 0)}/{MAX_RULES_LENGTH}
                </span>
              </div>
              <textarea
                name="rules"
                rows="2"
                maxLength={MAX_RULES_LENGTH}
                value={formData.rules}
                onChange={handleChange}
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
              />
            </div>

            <div>
              <label className="block text-xs font-bold text-[#141b2b] mb-1">
                Attendee Information
              </label>
              <textarea
                name="attendee_information"
                rows="2"
                value={formData.attendee_information}
                onChange={handleChange}
                placeholder="Arrival instructions, gate entry notes, or what attendees should bring..."
                className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
              />
            </div>

            {/* Contact Information */}
            <div className="pt-2 border-t border-[#dce2f7]">
              <span className="text-xs font-bold text-[#141b2b] block mb-2">
                Event Contact Details
              </span>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                <div>
                  <label className="block text-[11px] text-[#3d4947] mb-0.5">Name</label>
                  <input
                    type="text"
                    name="contact_name"
                    value={formData.contact_name}
                    onChange={handleChange}
                    className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                  />
                </div>
                <div>
                  <label className="block text-[11px] text-[#3d4947] mb-0.5">Email</label>
                  <input
                    type="email"
                    name="contact_email"
                    value={formData.contact_email}
                    onChange={handleChange}
                    className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                  />
                </div>
                <div>
                  <label className="block text-[11px] text-[#3d4947] mb-0.5">Phone</label>
                  <input
                    type="text"
                    name="contact_phone"
                    value={formData.contact_phone}
                    onChange={handleChange}
                    className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                  />
                </div>
              </div>
            </div>
          </div>

          {/* Structural Fields: Enabled ONLY for DRAFT */}
          {isDraft ? (
            <div className="pt-3 border-t border-[#dce2f7] space-y-3">
              <span className="text-xs font-bold text-[#00685f] block uppercase tracking-wider">
                Draft Structural Settings
              </span>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-bold text-[#141b2b] mb-1">
                    Category
                  </label>
                  <select
                    name="category_id"
                    value={formData.category_id}
                    onChange={handleChange}
                    className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b] bg-white"
                  >
                    <option value="">Select Category</option>
                    {(Array.isArray(categories) ? categories : []).map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.name}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block text-xs font-bold text-[#141b2b] mb-1">
                    Event Type
                  </label>
                  <select
                    name="event_type"
                    value={formData.event_type}
                    onChange={handleChange}
                    className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b] bg-white"
                  >
                    <option value="PHYSICAL">Physical Venue</option>
                    <option value="ONLINE">Online Stream</option>
                    <option value="HYBRID">Hybrid</option>
                  </select>
                </div>
              </div>

              {formData.event_type !== "PHYSICAL" && (
                <div>
                  <label className="block text-xs font-bold text-[#141b2b] mb-1">
                    Online Streaming URL
                  </label>
                  <input
                    type="url"
                    name="online_url"
                    value={formData.online_url}
                    onChange={handleChange}
                    className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                    placeholder="https://..."
                  />
                </div>
              )}

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-bold text-[#141b2b] mb-1">
                    Event Date
                  </label>
                  <input
                    type="date"
                    name="event_date"
                    value={formData.event_date}
                    onChange={handleChange}
                    className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                  />
                </div>

                <div>
                  <label className="block text-xs font-bold text-[#141b2b] mb-1">
                    Max Tickets / User
                  </label>
                  <input
                    type="number"
                    name="booking_limit_per_user"
                    min="1"
                    max="50"
                    value={formData.booking_limit_per_user}
                    onChange={handleChange}
                    className="w-full text-xs px-3 py-2 border border-[#bcc9c6] rounded-lg focus:outline-none focus:border-[#141b2b]"
                  />
                </div>
              </div>

              {/* Cancellation Settings (Draft Only) */}
              <div className="pt-3 border-t border-[#dce2f7] space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-bold text-[#141b2b]">
                    Cancellation & Refund Settings
                  </span>
                  {loadingDetails && (
                    <span className="text-[11px] text-[#3d4947]">
                      Loading saved policy...
                    </span>
                  )}
                </div>

                {formData.hasCancellationData ? (
                  <div className="space-y-3 bg-[#f9f9ff] border border-[#dce2f7] rounded-xl p-3">
                    <label className="flex items-center gap-2 text-xs font-medium text-[#141b2b] cursor-pointer select-none">
                      <input
                        type="checkbox"
                        checked={Boolean(formData.cancellation_allowed)}
                        onChange={(e) =>
                          handleCancellationChange({
                            allowCancellation: e.target.checked,
                          })
                        }
                        className="rounded border-[#bcc9c6] text-[#00685f] focus:ring-[#00685f]"
                      />
                      <span>Allow customers to cancel tickets</span>
                    </label>

                    {formData.cancellation_allowed ? (
                      <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                        <div>
                          <label className="block text-[11px] font-semibold text-[#3d4947] mb-1">
                            Deadline (hours) *
                          </label>
                          <input
                            type="number"
                            min="1"
                            step="1"
                            value={formData.cancellation_deadline_hours}
                            onChange={(e) =>
                              handleCancellationChange({
                                cancellation_deadline_hours: e.target.value,
                              })
                            }
                            placeholder="e.g. 24"
                            className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg bg-white focus:outline-none focus:border-[#141b2b]"
                          />
                        </div>

                        <div>
                          <label className="block text-[11px] font-semibold text-[#3d4947] mb-1">
                            Refund Policy *
                          </label>
                          <select
                            value={formData.refund_policy}
                            onChange={(e) =>
                              handleCancellationChange({
                                refundPolicy: e.target.value,
                              })
                            }
                            className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg bg-white focus:outline-none focus:border-[#141b2b]"
                          >
                            <option value="" disabled>
                              Select policy
                            </option>
                            <option value="FULL">Full (100%)</option>
                            <option value="PARTIAL">Partial (1–99%)</option>
                            <option value="NO_REFUND">No Refund (0%)</option>
                          </select>
                        </div>

                        <div>
                          <label className="block text-[11px] font-semibold text-[#3d4947] mb-1">
                            Refund % {formData.refund_policy === "PARTIAL" ? "*" : ""}
                          </label>
                          {formData.refund_policy === "PARTIAL" ? (
                            <input
                              type="number"
                              min="1"
                              max="99"
                              step="1"
                              placeholder="1-99"
                              value={formData.refund_percentage}
                              onChange={(e) =>
                                handleCancellationChange({
                                  refundPercentage: e.target.value,
                                })
                              }
                              className="w-full text-xs px-2.5 py-1.5 border border-[#bcc9c6] rounded-lg bg-white focus:outline-none focus:border-[#141b2b]"
                            />
                          ) : (
                            <div className="text-xs px-2.5 py-1.5 rounded-lg bg-[#eef0fb] text-[#141b2b] font-semibold">
                              {formData.refund_policy === "FULL"
                                ? "100%"
                                : formData.refund_policy === "NO_REFUND"
                                ? "0%"
                                : "—"}
                            </div>
                          )}
                        </div>
                      </div>
                    ) : (
                      <p className="text-[11px] text-[#3d4947]">
                        Cancellation disabled — normalized to No Refund (0%, 0h deadline).
                      </p>
                    )}

                    {cancellationValidationError && (
                      <p className="text-xs font-medium text-[#ba1a1a]">
                        {cancellationValidationError}
                      </p>
                    )}
                  </div>
                ) : (
                  <p className="text-[11px] text-[#3d4947]">
                    {loadingDetails
                      ? "Loading cancellation configuration..."
                      : "Existing cancellation settings will remain unchanged unless loaded."}
                  </p>
                )}
              </div>
            </div>
          ) : (
            <div className="pt-3 border-t border-[#dce2f7] bg-[#f9f9ff] p-3 rounded-xl border border-dashed text-xs text-[#3d4947] flex items-center gap-2">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                <rect x="3" y="11" width="18" height="11" rx="2" ry="2" />
                <path d="M7 11V7a5 5 0 0 1 10 0v4" />
              </svg>
              <span>Structural settings (Dates, Venue, Ticket Inventory) are locked on published events.</span>
            </div>
          )}

          {/* Modal Footer */}
          <div className="pt-4 border-t border-[#dce2f7] flex items-center justify-end gap-2 shrink-0">
            <button
              type="button"
              onClick={onClose}
              disabled={submitting}
              className="px-4 py-2 text-xs font-semibold text-[#3d4947] hover:bg-[#eef0fb] rounded-lg transition-colors cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="bg-[#141b2b] hover:bg-[#2a3449] text-white text-xs font-semibold px-5 py-2 rounded-lg transition-colors cursor-pointer flex items-center gap-2 shadow-sm disabled:opacity-50"
            >
              {submitting ? "Saving Changes..." : "Save Changes"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
