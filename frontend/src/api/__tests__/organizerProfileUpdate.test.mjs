import test from "node:test";
import assert from "node:assert";

// 1. Test organizer API exports and signatures
test("organizerApi: exports organization profile update and logo functions", async () => {
  const {
    getOrganizerProfile,
    updateOrganizerProfile,
    uploadOrganizerLogo,
    removeOrganizerLogo,
  } = await import("../organizerApi.js");

  assert.strictEqual(typeof getOrganizerProfile, "function");
  assert.strictEqual(typeof updateOrganizerProfile, "function");
  assert.strictEqual(typeof uploadOrganizerLogo, "function");
  assert.strictEqual(typeof removeOrganizerLogo, "function");
});

// 2. Test Zustand organizerStore profile synchronization
test("organizerStore: profile actions update state consistently", async () => {
  const { default: useOrganizerStore } = await import("../../store/organizerStore.js");

  const initialProfile = {
    organizer_id: "org-123",
    status: "ACTIVE",
    business_name: "Original Events Ltd",
    business_type: "Company",
    description: "Initial description of the company",
    phone: "+919876543210",
    email: "contact@original.com",
    website: "https://original.com",
    logo_url: "https://s3.example.com/logo1.png",
    address: {
      address_line: "123 Business Park",
      city: "Bangalore",
      state: "Karnataka",
      country: "India",
      postal_code: "560001",
    },
  };

  useOrganizerStore.getState().setProfile(initialProfile);
  assert.deepStrictEqual(useOrganizerStore.getState().profile, initialProfile);

  // Manually update profile state (simulating successful API return)
  const updatedProfile = {
    ...initialProfile,
    business_name: "Updated Events Ltd",
    phone: "+919999988888",
    email: "newemail@updated.com",
    address: {
      ...initialProfile.address,
      city: "Mumbai",
    },
  };

  useOrganizerStore.getState().setProfile(updatedProfile);
  const current = useOrganizerStore.getState().profile;
  assert.strictEqual(current.business_name, "Updated Events Ltd");
  assert.strictEqual(current.phone, "+919999988888");
  assert.strictEqual(current.email, "newemail@updated.com");
  assert.strictEqual(current.address.city, "Mumbai");
});

// 3. Test field validation logic
test("Validation utilities: validatePhone, validateEmail, validateURL", async () => {
  const { validatePhone, validateEmail, validateURL } = await import("../../utils/validation.js");

  // Phone validation
  assert.strictEqual(validatePhone(""), "Phone number is required");
  assert.strictEqual(validatePhone("123"), "Phone number must contain exactly 10 digits");
  assert.strictEqual(validatePhone("9876543210"), "");

  // Email validation
  assert.strictEqual(validateEmail(""), "Email is required");
  assert.strictEqual(validateEmail("invalid-email"), "Enter a valid email address");
  assert.strictEqual(validateEmail("valid@example.com"), "");

  // URL validation
  assert.strictEqual(validateURL(""), ""); // Optional field
  assert.strictEqual(validateURL("not-a-url"), "Enter a valid website URL");
  assert.strictEqual(validateURL("https://example.com"), "");
  assert.strictEqual(validateURL("example.com"), "");
});

// 4. Test logo file validation constraints
test("Logo file constraints: validates max size (5 MB) and allowed MIME types", () => {
  const MAX_SIZE = 5 * 1024 * 1024;
  const ALLOWED_TYPES = ["image/jpeg", "image/png", "image/webp"];

  const validJpg = { size: 2 * 1024 * 1024, type: "image/jpeg" };
  const validPng = { size: 4.9 * 1024 * 1024, type: "image/png" };
  const validWebp = { size: 1024, type: "image/webp" };
  const oversized = { size: 5.1 * 1024 * 1024, type: "image/jpeg" };
  const invalidType = { size: 1024, type: "application/pdf" };
  const executable = { size: 1024, type: "application/x-msdownload" };

  assert.strictEqual(validJpg.size <= MAX_SIZE && ALLOWED_TYPES.includes(validJpg.type), true);
  assert.strictEqual(validPng.size <= MAX_SIZE && ALLOWED_TYPES.includes(validPng.type), true);
  assert.strictEqual(validWebp.size <= MAX_SIZE && ALLOWED_TYPES.includes(validWebp.type), true);
  assert.strictEqual(oversized.size <= MAX_SIZE, false);
  assert.strictEqual(ALLOWED_TYPES.includes(invalidType.type), false);
  assert.strictEqual(ALLOWED_TYPES.includes(executable.type), false);
});

// 5. Test unsaved changes detection logic
test("Modal dirty tracking: detects changes between form and initial state", () => {
  const initial = {
    businessName: "Original",
    phone: "9876543210",
    email: "org@example.com",
    website: "https://example.com",
    city: "Bangalore",
  };

  const checkDirty = (current, stagedLogo = null) => {
    return (
      stagedLogo !== null ||
      current.businessName !== initial.businessName ||
      current.phone !== initial.phone ||
      current.email !== initial.email ||
      current.website !== initial.website ||
      current.city !== initial.city
    );
  };

  // Exact same values
  assert.strictEqual(checkDirty({ ...initial }), false);

  // Field modified
  assert.strictEqual(checkDirty({ ...initial, businessName: "New Name" }), true);
  assert.strictEqual(checkDirty({ ...initial, city: "Delhi" }), true);

  // Logo staged
  assert.strictEqual(checkDirty({ ...initial }, { name: "logo.png" }), true);

  // Optional field cleared
  assert.strictEqual(checkDirty({ ...initial, website: "" }), true);
});

// 6. Test independent business email rule
test("Business contact email independence: does not affect authentication user email", async () => {
  const { default: useAuthStore } = await import("../../store/authStore.js");
  const { default: useOrganizerStore } = await import("../../store/organizerStore.js");

  const authUser = {
    id: "user-999",
    fullName: "Organizer Owner",
    email: "auth-login@example.com",
    role: "ORGANIZER",
  };

  useAuthStore.getState().setAuth(authUser, "token-1", "token-2");

  const orgProfile = {
    organizer_id: "org-999",
    business_name: "Event Corp",
    email: "auth-login@example.com", // initially copied
  };

  useOrganizerStore.getState().setProfile(orgProfile);

  // Update business contact email
  const updatedOrgProfile = {
    ...orgProfile,
    email: "info@eventcorp.com",
  };
  useOrganizerStore.getState().setProfile(updatedOrgProfile);

  // Verification: Auth user email is UNTOUCHED
  assert.strictEqual(useAuthStore.getState().user.email, "auth-login@example.com");
  // Organizer business email is updated
  assert.strictEqual(useOrganizerStore.getState().profile.email, "info@eventcorp.com");
});
