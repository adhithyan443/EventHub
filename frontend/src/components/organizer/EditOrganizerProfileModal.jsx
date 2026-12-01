import { useState, useEffect, useRef } from "react";
import useOrganizerStore from "../../store/organizerStore";
import { validatePhone, validateURL, validateEmail } from "../../utils/validation";
import notify from "../../utils/toast";

const BUSINESS_TYPES = ["Company", "Individual", "Partnership"];
const MAX_LOGO_SIZE = 5 * 1024 * 1024; // 5 MB
const ALLOWED_LOGO_TYPES = ["image/jpeg", "image/png", "image/webp"];

export default function EditOrganizerProfileModal({ isOpen, onClose, onSuccess }) {
  const profile = useOrganizerStore((state) => state.profile);
  const updateProfile = useOrganizerStore((state) => state.updateProfile);
  const uploadLogo = useOrganizerStore((state) => state.uploadLogo);
  const removeLogo = useOrganizerStore((state) => state.removeLogo);

  const fileInputRef = useRef(null);
  const modalRef = useRef(null);

  const [formData, setFormData] = useState({
    businessName: "",
    businessType: "Company",
    description: "",
    phone: "",
    email: "",
    website: "",
    addressLine: "",
    city: "",
    state: "",
    country: "",
    postalCode: "",
  });

  const [initialData, setInitialData] = useState({ ...formData });
  const [selectedLogoFile, setSelectedLogoFile] = useState(null);
  const [logoPreviewUrl, setLogoPreviewUrl] = useState("");
  const [logoError, setLogoError] = useState("");
  const [errors, setErrors] = useState({});
  const [touched, setTouched] = useState({});
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [isRemovingLogo, setIsRemovingLogo] = useState(false);

  // Sync profile data when modal opens or profile changes
  useEffect(() => {
    if (isOpen && profile) {
      const address = profile.address || {};
      const initial = {
        businessName: profile.business_name || "",
        businessType: profile.business_type || "Company",
        description: profile.description || "",
        phone: profile.phone || "",
        email: profile.email || "",
        website: profile.website || "",
        addressLine: address.address_line || "",
        city: address.city || "",
        state: address.state || "",
        country: address.country || "",
        postalCode: address.postal_code || "",
      };
      setFormData(initial);
      setInitialData(initial);
      setSelectedLogoFile(null);
      setLogoPreviewUrl(profile.logo_url || "");
      setLogoError("");
      setErrors({});
      setTouched({});
      setIsSubmitting(false);
      setIsRemovingLogo(false);
    }
  }, [isOpen, profile]);

  // Clean up blob URL on unmount or when preview changes
  useEffect(() => {
    return () => {
      if (logoPreviewUrl && logoPreviewUrl.startsWith("blob:")) {
        URL.revokeObjectURL(logoPreviewUrl);
      }
    };
  }, [logoPreviewUrl]);

  // Handle ESC key to close modal with unsaved changes check
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (e.key === "Escape" && isOpen && !isSubmitting) {
        handleAttemptClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [isOpen, isSubmitting, formData, initialData, selectedLogoFile]);

  if (!isOpen) return null;

  const isDirty =
    selectedLogoFile !== null ||
    formData.businessName !== initialData.businessName ||
    formData.businessType !== initialData.businessType ||
    formData.description !== initialData.description ||
    formData.phone !== initialData.phone ||
    formData.email !== initialData.email ||
    formData.website !== initialData.website ||
    formData.addressLine !== initialData.addressLine ||
    formData.city !== initialData.city ||
    formData.state !== initialData.state ||
    formData.country !== initialData.country ||
    formData.postalCode !== initialData.postalCode;

  const handleAttemptClose = () => {
    if (isDirty && !isSubmitting) {
      const confirmDiscard = window.confirm("You have unsaved changes. Are you sure you want to discard them?");
      if (!confirmDiscard) return;
    }
    if (logoPreviewUrl && logoPreviewUrl.startsWith("blob:")) {
      URL.revokeObjectURL(logoPreviewUrl);
    }
    onClose();
  };

  const validateField = (field, value) => {
    switch (field) {
      case "businessName": {
        const trimmed = value.trim();
        if (!trimmed) return "Business name is required";
        if (trimmed.length < 2) return "Business name must contain at least 2 characters";
        if (trimmed.length > 255) return "Business name must not exceed 255 characters";
        return "";
      }
      case "businessType": {
        if (!BUSINESS_TYPES.includes(value)) return "Please select a valid business type";
        return "";
      }
      case "description": {
        const trimmed = value.trim();
        if (!trimmed) return "Business description is required";
        if (trimmed.length < 10) return "Description must contain at least 10 characters";
        return "";
      }
      case "phone": {
        return validatePhone(value);
      }
      case "email": {
        return validateEmail(value);
      }
      case "website": {
        return validateURL(value);
      }
      case "addressLine": {
        if (!value.trim()) return "Address line is required";
        return "";
      }
      case "city": {
        if (!value.trim()) return "City is required";
        return "";
      }
      case "state": {
        if (!value.trim()) return "State is required";
        return "";
      }
      case "country": {
        if (!value.trim()) return "Country is required";
        return "";
      }
      case "postalCode": {
        if (!value.trim()) return "Postal code is required";
        return "";
      }
      default:
        return "";
    }
  };

  const validateAll = () => {
    const newErrors = {};
    Object.keys(formData).forEach((key) => {
      const err = validateField(key, formData[key]);
      if (err) newErrors[key] = err;
    });
    setErrors(newErrors);
    return Object.keys(newErrors).length === 0;
  };

  const handleChange = (field, value) => {
    setFormData((prev) => ({ ...prev, [field]: value }));
    if (touched[field]) {
      const err = validateField(field, value);
      setErrors((prev) => ({ ...prev, [field]: err }));
    }
  };

  const handleBlur = (field) => {
    setTouched((prev) => ({ ...prev, [field]: true }));
    const err = validateField(field, formData[field]);
    setErrors((prev) => ({ ...prev, [field]: err }));
  };

  const handleLogoFileChange = (e) => {
    const file = e.target.files?.[0];
    if (!file) return;

    // Reset input value so same file can be chosen again if needed
    e.target.value = "";
    setLogoError("");

    if (!ALLOWED_LOGO_TYPES.includes(file.type)) {
      setLogoError("Please select a JPEG, PNG, or WebP image.");
      notify.error("Invalid image format. Only JPEG, PNG, and WebP are allowed.");
      return;
    }

    if (file.size > MAX_LOGO_SIZE) {
      setLogoError("Logo file must not exceed 5 MB.");
      notify.error("Logo file must not exceed 5 MB.");
      return;
    }

    if (logoPreviewUrl && logoPreviewUrl.startsWith("blob:")) {
      URL.revokeObjectURL(logoPreviewUrl);
    }

    const preview = URL.createObjectURL(file);
    setSelectedLogoFile(file);
    setLogoPreviewUrl(preview);
    setLogoError("");
  };

  const handleRemoveExistingLogo = async () => {
    if (selectedLogoFile) {
      if (logoPreviewUrl && logoPreviewUrl.startsWith("blob:")) {
        URL.revokeObjectURL(logoPreviewUrl);
      }
      setSelectedLogoFile(null);
      setLogoPreviewUrl(profile?.logo_url || "");
      setLogoError("");
      return;
    }

    if (!profile?.logo_url) return;

    if (!window.confirm("Are you sure you want to remove your organization logo?")) {
      return;
    }

    setIsRemovingLogo(true);
    try {
      await removeLogo();
      setLogoPreviewUrl("");
      setSelectedLogoFile(null);
      notify.success("Organization logo removed successfully.");
    } catch (err) {
      const msg = err.response?.data?.message || err.message || "Failed to remove logo.";
      notify.error(msg);
    } finally {
      setIsRemovingLogo(false);
    }
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    setTouched({
      businessName: true,
      businessType: true,
      description: true,
      phone: true,
      email: true,
      website: true,
      addressLine: true,
      city: true,
      state: true,
      country: true,
      postalCode: true,
    });

    if (!validateAll()) {
      notify.error("Please resolve form validation errors before saving.");
      return;
    }

    setIsSubmitting(true);

    let textUpdateSuccess = false;
    let logoUpdateSuccess = false;
    let textErrorMsg = "";
    let logoErrorMsg = "";

    try {
      // 1. Submit text profile update
      const payload = {
        business_name: formData.businessName.trim(),
        business_type: formData.businessType.trim(),
        description: formData.description.trim(),
        phone: formData.phone.trim(),
        email: formData.email.trim().toLowerCase(),
        website: formData.website.trim(),
        address_line: formData.addressLine.trim(),
        city: formData.city.trim(),
        state: formData.state.trim(),
        country: formData.country.trim(),
        postal_code: formData.postalCode.trim(),
      };

      await updateProfile(payload);
      textUpdateSuccess = true;
    } catch (err) {
      textErrorMsg = err.response?.data?.message || err.message || "Failed to update profile details.";
    }

    // 2. Submit logo upload if a new logo file was staged
    if (selectedLogoFile) {
      try {
        await uploadLogo(selectedLogoFile);
        logoUpdateSuccess = true;
        setSelectedLogoFile(null);
      } catch (err) {
        logoErrorMsg = err.response?.data?.message || err.message || "Failed to upload organization logo.";
      }
    }

    setIsSubmitting(false);

    // Provide clear, honest feedback
    if (textUpdateSuccess && (selectedLogoFile ? logoUpdateSuccess : true)) {
      notify.success(
        selectedLogoFile
          ? "Organization profile and logo updated successfully!"
          : "Organization profile updated successfully!"
      );
      if (onSuccess) onSuccess();
      onClose();
    } else if (textUpdateSuccess && !logoUpdateSuccess) {
      notify.warn(`Profile information saved, but logo upload failed: ${logoErrorMsg}`);
      if (onSuccess) onSuccess();
      // Keep modal open so organizer can retry or see the logo failure
    } else {
      notify.error(textErrorMsg || "Failed to update organization profile.");
    }
  };

  const inputClass = (hasError) =>
    `w-full border rounded-xl px-3.5 py-2.5 text-sm text-[#141b2b] bg-white outline-none transition-all placeholder:text-[#8e9099] ${
      hasError
        ? "border-red-400 focus:border-red-500 focus:ring-2 focus:ring-red-100"
        : "border-[#bcc9c6]/80 focus:border-[#00685f] focus:ring-2 focus:ring-[#00685f]/15"
    } disabled:bg-[#f3f4f6] disabled:cursor-not-allowed`;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-xs overflow-y-auto"
      role="dialog"
      aria-modal="true"
      aria-labelledby="edit-profile-modal-title"
    >
      <div
        ref={modalRef}
        className="bg-white rounded-3xl border border-[#bcc9c6]/40 shadow-2xl w-full max-w-3xl my-8 overflow-hidden flex flex-col max-h-[90vh]"
      >
        {/* Modal Header */}
        <div className="flex items-center justify-between px-6 py-5 border-b border-[#bcc9c6]/30 shrink-0 bg-white">
          <div className="flex flex-col gap-0.5">
            <h2 id="edit-profile-modal-title" className="text-xl font-bold text-[#141b2b]">
              Edit Organization Profile
            </h2>
            <p className="text-xs text-[#565e74]">
              Update your public business details, logo, and registered address.
            </p>
          </div>
          <button
            type="button"
            onClick={handleAttemptClose}
            disabled={isSubmitting}
            className="p-2 text-[#565e74] hover:text-[#141b2b] rounded-xl hover:bg-[#00685f]/5 transition-colors cursor-pointer disabled:opacity-50"
            aria-label="Close modal"
          >
            <svg className="size-5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>

        {/* Modal Form Body */}
        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-6">
          {/* Section: Organization Logo */}
          <div className="bg-[#f9f9ff] border border-[#bcc9c6]/40 rounded-2xl p-5">
            <h3 className="text-sm font-bold text-[#141b2b] mb-1">Organization Logo</h3>
            <p className="text-xs text-[#565e74] mb-4">
              Upload a clear logo for your brand (JPEG, PNG, WebP up to 5 MB).
            </p>

            <div className="flex flex-col sm:flex-row items-start sm:items-center gap-5">
              {/* Logo Preview */}
              <div className="relative size-20 rounded-2xl border border-[#bcc9c6]/60 overflow-hidden bg-white shrink-0 flex items-center justify-center shadow-2xs">
                {logoPreviewUrl ? (
                  <img
                    src={logoPreviewUrl}
                    alt="Organization Logo Preview"
                    className="size-full object-cover"
                  />
                ) : (
                  <span className="text-2xl font-bold text-[#00685f]">
                    {(formData.businessName || "O").charAt(0).toUpperCase()}
                  </span>
                )}
              </div>

              {/* Logo Action Buttons */}
              <div className="flex flex-wrap items-center gap-2.5">
                <input
                  ref={fileInputRef}
                  type="file"
                  accept="image/jpeg,image/png,image/webp"
                  className="hidden"
                  onChange={handleLogoFileChange}
                />
                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  disabled={isSubmitting || isRemovingLogo}
                  className="px-3.5 py-2 rounded-xl bg-white border border-[#bcc9c6]/80 hover:border-[#00685f] hover:bg-[#00685f]/5 text-xs font-semibold text-[#141b2b] hover:text-[#00685f] transition-all cursor-pointer shadow-2xs disabled:opacity-50"
                >
                  {logoPreviewUrl ? "Replace Logo" : "Upload Logo"}
                </button>

                {(logoPreviewUrl || selectedLogoFile) && (
                  <button
                    type="button"
                    onClick={handleRemoveExistingLogo}
                    disabled={isSubmitting || isRemovingLogo}
                    className="px-3.5 py-2 rounded-xl bg-white border border-red-200 hover:bg-red-50 text-xs font-semibold text-red-600 transition-all cursor-pointer shadow-2xs disabled:opacity-50"
                  >
                    {isRemovingLogo ? "Removing..." : selectedLogoFile ? "Cancel New Logo" : "Remove Logo"}
                  </button>
                )}
              </div>
            </div>

            {selectedLogoFile && (
              <p className="text-xs text-[#00685f] mt-2 font-medium">
                New logo selected: {selectedLogoFile.name} ({(selectedLogoFile.size / 1024).toFixed(1)} KB) — will upload on save.
              </p>
            )}

            {logoError && (
              <p className="text-xs text-red-500 mt-2 font-medium">{logoError}</p>
            )}
          </div>

          {/* Section: Business Information */}
          <div className="space-y-4">
            <div className="border-b border-[#bcc9c6]/30 pb-2">
              <h3 className="text-sm font-bold text-[#141b2b]">Business Information</h3>
              <p className="text-xs text-[#565e74]">General profile and public contact details</p>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              {/* Business Name */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Business Name <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. Acme Entertainment"
                  value={formData.businessName}
                  onChange={(e) => handleChange("businessName", e.target.value)}
                  onBlur={() => handleBlur("businessName")}
                  disabled={isSubmitting}
                  className={inputClass(touched.businessName && errors.businessName)}
                />
                {touched.businessName && errors.businessName && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.businessName}</p>
                )}
              </div>

              {/* Business Type */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Business Type <span className="text-red-500">*</span>
                </label>
                <select
                  required
                  value={formData.businessType}
                  onChange={(e) => handleChange("businessType", e.target.value)}
                  onBlur={() => handleBlur("businessType")}
                  disabled={isSubmitting}
                  className={inputClass(touched.businessType && errors.businessType)}
                >
                  {BUSINESS_TYPES.map((type) => (
                    <option key={type} value={type}>
                      {type}
                    </option>
                  ))}
                </select>
                {touched.businessType && errors.businessType && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.businessType}</p>
                )}
              </div>

              {/* Contact Phone */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Contact Phone <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. +919876543210"
                  value={formData.phone}
                  onChange={(e) => handleChange("phone", e.target.value)}
                  onBlur={() => handleBlur("phone")}
                  disabled={isSubmitting}
                  className={inputClass(touched.phone && errors.phone)}
                />
                {touched.phone && errors.phone && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.phone}</p>
                )}
              </div>

              {/* Contact Email */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Business Contact Email <span className="text-red-500">*</span>
                </label>
                <input
                  type="email"
                  required
                  placeholder="e.g. contact@acme.com"
                  value={formData.email}
                  onChange={(e) => handleChange("email", e.target.value)}
                  onBlur={() => handleBlur("email")}
                  disabled={isSubmitting}
                  className={inputClass(touched.email && errors.email)}
                />
                {touched.email && errors.email && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.email}</p>
                )}
                <span className="text-[11px] text-[#565e74]">
                  This is your public organization email, independent of your personal login email.
                </span>
              </div>

              {/* Website */}
              <div className="sm:col-span-2 flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">Website (Optional)</label>
                <input
                  type="text"
                  placeholder="e.g. https://acme-events.com"
                  value={formData.website}
                  onChange={(e) => handleChange("website", e.target.value)}
                  onBlur={() => handleBlur("website")}
                  disabled={isSubmitting}
                  className={inputClass(touched.website && errors.website)}
                />
                {touched.website && errors.website && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.website}</p>
                )}
              </div>

              {/* Description */}
              <div className="sm:col-span-2 flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Organization Description <span className="text-red-500">*</span>
                </label>
                <textarea
                  rows={3}
                  required
                  placeholder="Provide an overview of your organization and the events you organize..."
                  value={formData.description}
                  onChange={(e) => handleChange("description", e.target.value)}
                  onBlur={() => handleBlur("description")}
                  disabled={isSubmitting}
                  className={inputClass(touched.description && errors.description)}
                />
                {touched.description && errors.description && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.description}</p>
                )}
              </div>
            </div>
          </div>

          {/* Section: Business Address */}
          <div className="space-y-4">
            <div className="border-b border-[#bcc9c6]/30 pb-2">
              <h3 className="text-sm font-bold text-[#141b2b]">Registered Business Address</h3>
              <p className="text-xs text-[#565e74]">Official location for invoicing and regulatory compliance</p>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              {/* Address Line */}
              <div className="sm:col-span-2 flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Address Line <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="Building, Street, Suite / Floor"
                  value={formData.addressLine}
                  onChange={(e) => handleChange("addressLine", e.target.value)}
                  onBlur={() => handleBlur("addressLine")}
                  disabled={isSubmitting}
                  className={inputClass(touched.addressLine && errors.addressLine)}
                />
                {touched.addressLine && errors.addressLine && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.addressLine}</p>
                )}
              </div>

              {/* City */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  City <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. Bangalore"
                  value={formData.city}
                  onChange={(e) => handleChange("city", e.target.value)}
                  onBlur={() => handleBlur("city")}
                  disabled={isSubmitting}
                  className={inputClass(touched.city && errors.city)}
                />
                {touched.city && errors.city && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.city}</p>
                )}
              </div>

              {/* State */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  State <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. Karnataka"
                  value={formData.state}
                  onChange={(e) => handleChange("state", e.target.value)}
                  onBlur={() => handleBlur("state")}
                  disabled={isSubmitting}
                  className={inputClass(touched.state && errors.state)}
                />
                {touched.state && errors.state && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.state}</p>
                )}
              </div>

              {/* Country */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Country <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. India"
                  value={formData.country}
                  onChange={(e) => handleChange("country", e.target.value)}
                  onBlur={() => handleBlur("country")}
                  disabled={isSubmitting}
                  className={inputClass(touched.country && errors.country)}
                />
                {touched.country && errors.country && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.country}</p>
                )}
              </div>

              {/* Postal Code */}
              <div className="flex flex-col gap-1.5">
                <label className="text-xs font-semibold text-[#141b2b]">
                  Postal Code <span className="text-red-500">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="e.g. 560001"
                  value={formData.postalCode}
                  onChange={(e) => handleChange("postalCode", e.target.value)}
                  onBlur={() => handleBlur("postalCode")}
                  disabled={isSubmitting}
                  className={inputClass(touched.postalCode && errors.postalCode)}
                />
                {touched.postalCode && errors.postalCode && (
                  <p className="text-xs text-red-500 mt-0.5">{errors.postalCode}</p>
                )}
              </div>
            </div>
          </div>
        </form>

        {/* Modal Footer Actions */}
        <div className="flex items-center justify-end gap-3 px-6 py-4 border-t border-[#bcc9c6]/30 bg-[#f9f9ff] shrink-0">
          <button
            type="button"
            onClick={handleAttemptClose}
            disabled={isSubmitting}
            className="px-5 py-2.5 rounded-xl border border-[#bcc9c6]/80 hover:bg-white text-xs font-semibold text-[#141b2b] transition-colors cursor-pointer disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={handleSubmit}
            disabled={isSubmitting || !isDirty}
            className="px-6 py-2.5 rounded-xl bg-[#00685f] hover:bg-[#00524b] text-white text-xs font-bold transition-all shadow-xs cursor-pointer flex items-center justify-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {isSubmitting ? (
              <>
                <svg className="animate-spin size-3.5 text-white" fill="none" viewBox="0 0 24 24">
                  <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                  <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v8H4z" />
                </svg>
                Saving Changes...
              </>
            ) : (
              "Save Changes"
            )}
          </button>
        </div>
      </div>
    </div>
  );
}
