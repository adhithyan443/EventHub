import { create } from "zustand";
import {
  applyAsOrganizer,
  getOrganizerApplication,
  getOrganizerProfile,
  resubmitOrganizerApplication,
  updateOrganizerProfile,
  uploadOrganizerLogo,
  removeOrganizerLogo,
} from "../api/organizerApi.js";

const DRAFT_STORAGE_KEY = "eventhub_organizer_draft";

const initialData = {
  currentStep: 1,

  // Non-sensitive information (can be saved to draft)
  businessName: "",
  businessType: "",
  description: "",
  phone: "",
  website: "",

  // Business Address fields
  addressLine: "",
  city: "",
  state: "",
  country: "",
  postalCode: "",

  // Sensitive information (kept in memory only, NEVER stored in localStorage)
  panNumber: "",
  gstNumber: "",
  bankName: "",
  accountHolderName: "",
  accountNumber: "",
  confirmAccount: "",
  ifscCode: "",

  verificationDocument: null,
  verificationDocumentUrl: "",

  businessLogo: null,
  businessLogoPreview: "",
  businessLogoMeta: null,
  businessLogoUrl: "",

  // Status & Submission metadata
  termsAccepted: false,
  applicationSubmitted: false,
  applicationStatus: null,
  applicationId: null,
  rejectionReason: "",
  submissionDate: null,

  // Resubmission & Lifecycle states
  isResubmission: false,
  isCheckingApplication: false,
  fetchError: null,

  // Submission state
  isSubmitting: false,
  submitError: null,

  //profile
  profile: null,
  isProfileLoading: false,
  profileError: null,
};

function getSavedDraft() {
  try {
    const raw = localStorage.getItem(DRAFT_STORAGE_KEY);

    if (!raw) return null;

    const parsed = JSON.parse(raw);

    return {
      businessName: parsed.businessName || "",
      businessType: parsed.businessType || "",
      description: parsed.description || "",
      phone: parsed.phone || "",
      website: parsed.website || "",
      addressLine: parsed.addressLine || "",
      city: parsed.city || "",
      state: parsed.state || "",
      country: parsed.country || "",
      postalCode: parsed.postalCode || "",
      currentStep: parsed.currentStep || 1,
    };
  } catch {
    return null;
  }
}

const savedDraft = getSavedDraft();

const useOrganizerStore = create((set, get) => ({
  ...initialData,
  ...(savedDraft || {}),

  setField: (field, value) => {
    set({ [field]: value });
  },

  setMultipleFields: (fields) => {
    set(fields);
  },

  setCurrentStep: (step) => {
    set({ currentStep: step });
  },

  setVerificationDocument: (doc) => {
    const current = get().verificationDocument;
    if (
      current?.previewUrl &&
      typeof current.previewUrl === "string" &&
      current.previewUrl.startsWith("blob:") &&
      current.previewUrl !== doc?.previewUrl
    ) {
      URL.revokeObjectURL(current.previewUrl);
    }
    set({ verificationDocument: doc });
  },

  removeVerificationDocument: () => {
    const current = get().verificationDocument;
    if (
      current?.previewUrl &&
      typeof current.previewUrl === "string" &&
      current.previewUrl.startsWith("blob:")
    ) {
      URL.revokeObjectURL(current.previewUrl);
    }
    set({ verificationDocument: null, verificationDocumentUrl: "" });
  },

  setBusinessLogo: (file, previewUrl, meta = null) => {
    const currentPreview = get().businessLogoPreview;
    if (
      currentPreview &&
      typeof currentPreview === "string" &&
      currentPreview.startsWith("blob:") &&
      currentPreview !== previewUrl
    ) {
      URL.revokeObjectURL(currentPreview);
    }
    set({
      businessLogo: file,
      businessLogoPreview: previewUrl,
      businessLogoMeta:
        meta ||
        (file ? { name: file.name, size: "", isExisting: false } : null),
    });
  },

  removeBusinessLogo: () => {
    const currentPreview = get().businessLogoPreview;
    if (
      currentPreview &&
      typeof currentPreview === "string" &&
      currentPreview.startsWith("blob:")
    ) {
      URL.revokeObjectURL(currentPreview);
    }
    set({
      businessLogo: null,
      businessLogoPreview: "",
      businessLogoMeta: null,
      businessLogoUrl: "",
    });
  },

  cleanupObjectUrls: () => {
    const state = get();
    if (
      state.verificationDocument?.previewUrl &&
      typeof state.verificationDocument.previewUrl === "string" &&
      state.verificationDocument.previewUrl.startsWith("blob:")
    ) {
      URL.revokeObjectURL(state.verificationDocument.previewUrl);
    }
    if (
      state.businessLogoPreview &&
      typeof state.businessLogoPreview === "string" &&
      state.businessLogoPreview.startsWith("blob:")
    ) {
      URL.revokeObjectURL(state.businessLogoPreview);
    }
  },

  saveDraft: () => {
    const state = get();

    const draft = {
      businessName: state.businessName,
      businessType: state.businessType,
      description: state.description,
      phone: state.phone,
      website: state.website,
      addressLine: state.addressLine,
      city: state.city,
      state: state.state,
      country: state.country,
      postalCode: state.postalCode,
      currentStep: state.currentStep,
    };

    try {
      localStorage.setItem(
        DRAFT_STORAGE_KEY,
        JSON.stringify(draft)
      );

      return true;
    } catch {
      return false;
    }
  },

  loadApplication: (application) => {
    if (!application) return;

    get().cleanupObjectUrls();

    const status = application.status || "PENDING";
    const isRejected = status === "REJECTED";

    const docUrl =
      application.verification_document_url ||
      application.verificationDocumentUrl ||
      "";
    const logoUrl =
      application.logo_url || application.businessLogoUrl || "";

    set({
      businessName: application.business_name || application.businessName || "",
      businessType: application.business_type || application.businessType || "",
      description:
        application.description ||
        application.business_description ||
        application.businessDescription ||
        "",
      phone:
        application.phone ||
        application.contact_phone ||
        application.contactPhone ||
        "",
      website: application.website || "",

      addressLine: application.address_line || application.addressLine || "",
      city: application.city || "",
      state: application.state || "",
      country: application.country || "",
      postalCode: application.postal_code || application.postalCode || "",

      panNumber: application.pan_number || application.panNumber || "",
      gstNumber: application.gst_number || application.gstNumber || "",

      bankName: application.bank_name || application.bankName || "",
      accountHolderName:
        application.account_holder_name ||
        application.accountHolderName ||
        "",
      accountNumber:
        application.account_number || application.accountNumber || "",
      confirmAccount:
        application.account_number || application.accountNumber || "",
      ifscCode: application.ifsc_code || application.ifscCode || "",

      verificationDocument: docUrl
        ? {
            name: "Previously uploaded document",
            size: "On file",
            type: docUrl.toLowerCase().includes(".pdf") ? "PDF" : "IMAGE",
            file: null,
            previewUrl: docUrl,
            isExisting: true,
          }
        : null,
      verificationDocumentUrl: docUrl,

      businessLogo: null,
      businessLogoPreview: logoUrl,
      businessLogoMeta: logoUrl
        ? {
            name: "Previously uploaded logo",
            size: "",
            isExisting: true,
          }
        : null,
      businessLogoUrl: logoUrl,

      applicationId: application.id || application.applicationId || null,
      applicationStatus: status,
      rejectionReason:
        application.rejection_reason || application.rejectionReason || "",
      submissionDate:
        application.created_at ||
        application.createdAt ||
        application.submissionDate ||
        null,

      applicationSubmitted: status === "PENDING" || status === "APPROVED",
      isResubmission: isRejected,
      termsAccepted: false,
      submitError: null,
      fetchError: null,
    });
  },

  fetchApplication: async () => {
    set({ isCheckingApplication: true, fetchError: null });

    try {
      const response = await getOrganizerApplication();
      const application = response?.data || response;

      if (application && (application.id || application.status)) {
        get().loadApplication(application);
        set({ isCheckingApplication: false });
        return { exists: true, application };
      } else {
        set({
          applicationStatus: null,
          applicationId: null,
          applicationSubmitted: false,
          isResubmission: false,
          isCheckingApplication: false,
        });
        return { exists: false, application: null };
      }
    } catch (error) {
      const statusCode = error?.response?.status;
      if (statusCode === 404) {
        // Genuine 404 / no application exists
        set({
          applicationStatus: null,
          applicationId: null,
          applicationSubmitted: false,
          isResubmission: false,
          isCheckingApplication: false,
          fetchError: null,
        });
        return { exists: false, application: null };
      }

      // Other errors: 401, 500, network error
      const message =
        error?.response?.data?.message ||
        error?.message ||
        "Failed to retrieve application status";

      set({
        isCheckingApplication: false,
        fetchError: message,
      });

      return { exists: false, error: message, status: statusCode };
    }
  },

  submitApplication: async () => {
    const state = get();

    set({
      isSubmitting: true,
      submitError: null,
    });

    try {
      // Build FormData payload using the exact backend snake_case contract
      const formData = new FormData();

      formData.append("business_name", state.businessName?.trim() || "");
      formData.append("business_type", state.businessType || "");
      formData.append("business_description", state.description?.trim() || "");
      formData.append("contact_phone", state.phone?.trim() || "");
      formData.append("website", state.website?.trim() || "");

      formData.append("address_line", state.addressLine?.trim() || "");
      formData.append("city", state.city?.trim() || "");
      formData.append("state", state.state?.trim() || "");
      formData.append("country", state.country?.trim() || "");
      formData.append("postal_code", state.postalCode?.trim() || "");

      formData.append("bank_name", state.bankName?.trim() || "");
      formData.append(
        "account_holder_name",
        state.accountHolderName?.trim() || ""
      );
      formData.append("account_number", state.accountNumber?.trim() || "");
      formData.append("ifsc_code", state.ifscCode?.trim().toUpperCase() || "");

      formData.append(
        "gst_number",
        state.gstNumber?.trim().toUpperCase() || ""
      );
      formData.append(
        "pan_number",
        state.panNumber?.trim().toUpperCase() || ""
      );

      // Attach verification document file
      if (state.verificationDocument?.file instanceof File) {
        formData.append(
          "verification_document",
          state.verificationDocument.file
        );
      }

      // Attach business logo file if selected (optional)
      if (state.businessLogo instanceof File) {
        formData.append("business_logo", state.businessLogo);
      }

      // Isolate new application vs resubmission endpoint call
      const submitAction = state.isResubmission
        ? resubmitOrganizerApplication
        : applyAsOrganizer;

      const response = await submitAction(formData);

      // Clean up local blob object URLs on successful submission
      get().cleanupObjectUrls();

      // Read the application information returned by the backend
      const application = response?.data || response;

      set({
        applicationSubmitted: true,
        applicationStatus: application?.status || "PENDING",
        applicationId:
          application?.id ||
          application?.applicationId ||
          state.applicationId ||
          null,
        submissionDate:
          application?.createdAt ||
          application?.created_at ||
          new Date().toISOString(),
        rejectionReason: "",
        isResubmission: false,
        isSubmitting: false,
        submitError: null,
      });

      // Remove the saved non-sensitive draft after successful submission
      try {
        localStorage.removeItem(DRAFT_STORAGE_KEY);
      } catch {
        // Ignore localStorage cleanup failures.
      }

      return response;
    } catch (error) {
      // Keep the error safe; never log sensitive request data
      const message =
        error?.response?.data?.message ||
        error?.message ||
        "Failed to submit organizer application";

      set({
        isSubmitting: false,
        submitError: message,
      });

      throw error;
    }
  },

  resetForm: () => {
    get().cleanupObjectUrls();
    try {
      localStorage.removeItem(DRAFT_STORAGE_KEY);
    } catch {
      // Ignore localStorage cleanup failures.
    }

    set({ ...initialData });
  },

  setProfile: (profile) => {
    set({
      profile,
      profileError: null,
    });
  },

  clearProfile: () => {
    set({
      profile: null,
      profileError: null,
    });
  },

  fetchProfile: async () => {
    set({
      isProfileLoading: true,
      profileError: null,
    });

    try {
      const response = await getOrganizerProfile();
      const profile = response?.data || response;

      if (!profile) {
        throw new Error("Organizer profile not found");
      }

      set({
        profile,
        isProfileLoading: false,
        profileError: null,
      });

      return profile;
    } catch (error) {
      const message =
        error?.response?.data?.message ||
        error?.message ||
        "Failed to retrieve organizer profile";

      set({
        isProfileLoading: false,
        profileError: message,
      });

      return null;
    }
  },

  updateProfile: async (payload) => {
    const response = await updateOrganizerProfile(payload);
    const updatedProfile = response?.data || response;
    set({
      profile: updatedProfile,
      profileError: null,
    });
    return updatedProfile;
  },

  uploadLogo: async (file) => {
    const response = await uploadOrganizerLogo(file);
    const updatedProfile = response?.data || response;
    set({
      profile: updatedProfile,
      profileError: null,
    });
    return updatedProfile;
  },

  removeLogo: async () => {
    const response = await removeOrganizerLogo();
    const updatedProfile = response?.data || response;
    set({
      profile: updatedProfile,
      profileError: null,
    });
    return updatedProfile;
  },

}));

export default useOrganizerStore;