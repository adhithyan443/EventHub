import { describe, it } from "node:test";
import assert from "node:assert/strict";

import apiClient from "../../api/client.js";
import { getCategories } from "../../api/organizerApi.js";
import {
  extractCategoriesPayload,
  findCategoryById,
  normalizeActiveCategories,
  normalizeCategoryOption,
  resolveCategorySelection,
} from "../categoryHelpers.js";

describe("categoryHelpers", () => {
  it("normalizes lowercase backend GET /api/v1/categories JSON payloads", () => {
    const backendPayload = {
      success: true,
      data: {
        categories: [
          {
            id: "d57f4065-bf15-4584-ace3-f7e730698b51",
            name: "Music",
            description: "Concerts and live gigs",
            status: "ACTIVE",
          },
          {
            id: "c4667f7b-05ee-4268-bf2a-afa5cd1f97c2",
            name: "Technology",
            description: "Conferences and meetups",
            status: "ACTIVE",
          },
        ],
      },
    };

    const options = normalizeActiveCategories(backendPayload);

    assert.deepEqual(options, [
      {
        id: "d57f4065-bf15-4584-ace3-f7e730698b51",
        name: "Music",
        status: "ACTIVE",
      },
      {
        id: "c4667f7b-05ee-4268-bf2a-afa5cd1f97c2",
        name: "Technology",
        status: "ACTIVE",
      },
    ]);
  });

  it("supports legacy PascalCase payloads, deduplicates ids, and excludes inactive items", () => {
    const options = normalizeActiveCategories({
      data: {
        categories: [
          { ID: "cat-1", Name: "Comedy", Status: "ACTIVE" },
          { id: "cat-1", name: "Comedy Duplicate", status: "ACTIVE" },
          { id: "cat-2", name: "Archived", status: "INACTIVE" },
          { id: "", name: "Invalid Missing ID", status: "ACTIVE" },
          { id: "cat-3", name: "   ", status: "ACTIVE" },
          { id: "cat-4", name: "Sports" },
        ],
      },
    });

    assert.deepEqual(options, [
      { id: "cat-1", name: "Comedy", status: "ACTIVE" },
      { id: "cat-4", name: "Sports", status: "ACTIVE" },
    ]);
  });

  it("returns empty arrays safely for empty or malformed responses", () => {
    assert.deepEqual(extractCategoriesPayload(null), []);
    assert.deepEqual(extractCategoriesPayload(undefined), []);
    assert.deepEqual(extractCategoriesPayload({ success: true, data: {} }), []);
    assert.deepEqual(normalizeActiveCategories({ success: true, data: { categories: [] } }), []);
    assert.equal(normalizeCategoryOption(null), null);
  });

  it("resolves category selection by id or case-insensitive name for edit hydration", () => {
    const options = normalizeActiveCategories([
      { id: "uuid-music", name: "Music", status: "ACTIVE" },
      { id: "uuid-tech", name: "Technology", status: "ACTIVE" },
    ]);

    const selected = findCategoryById(options, "uuid-tech");
    assert.deepEqual(selected, {
      id: "uuid-tech",
      name: "Technology",
      status: "ACTIVE",
    });

    // Existing categoryId preserves exact option and populates name
    assert.deepEqual(
      resolveCategorySelection(options, { categoryId: "uuid-tech", categoryName: "" }),
      { categoryId: "uuid-tech", category: "Technology" }
    );

    // Edit-mode draft with only category name resolves backend UUID
    assert.deepEqual(
      resolveCategorySelection(options, { categoryId: "", categoryName: "music" }),
      { categoryId: "uuid-music", category: "Music" }
    );

    // Unknown selection returns null
    assert.equal(
      resolveCategorySelection(options, { categoryId: "unknown-id", categoryName: "" }),
      null
    );
  });

  it("integrates organizerApi.getCategories lowercase payload with dropdown selection state", async () => {
    const originalGet = apiClient.get;
    let requestedPath = null;

    apiClient.get = async (url) => {
      requestedPath = url;
      return {
        data: {
          success: true,
          data: {
            categories: [
              { id: "6076b40e-9dc6-4875-809b-6836cba3c2e0", name: "Sports", status: "ACTIVE" },
            ],
          },
        },
      };
    };

    try {
      const response = await getCategories();
      assert.equal(requestedPath, "/categories");

      const options = normalizeActiveCategories(response);
      assert.equal(options.length, 1);

      const picked = findCategoryById(options, options[0].id);
      assert.equal(picked.id, "6076b40e-9dc6-4875-809b-6836cba3c2e0");
      assert.equal(picked.name, "Sports");

      // Mirrors Review & Publish step payload mapping (category_id: basicInformation.categoryId)
      const createPayload = { category_id: picked.id };
      assert.equal(createPayload.category_id, "6076b40e-9dc6-4875-809b-6836cba3c2e0");
    } finally {
      apiClient.get = originalGet;
    }
  });

  it("propagates API errors from getCategories so Step 1 can show the error + retry UI", async () => {
    const originalGet = apiClient.get;
    apiClient.get = async () => {
      throw new Error("Network error");
    };

    try {
      await assert.rejects(() => getCategories(), /Network error/);
    } finally {
      apiClient.get = originalGet;
    }
  });
});
