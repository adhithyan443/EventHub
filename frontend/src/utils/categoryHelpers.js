/**
 * Normalizes event categories returned by GET /api/v1/categories.
 * Handles lowercase backend JSON fields (`id`, `name`, `status`) as well as
 * legacy PascalCase fields (`ID`, `Name`, `Status`).
 */

export const extractCategoriesPayload = (response) => {
  if (Array.isArray(response)) {
    return response;
  }
  if (Array.isArray(response?.data?.categories)) {
    return response.data.categories;
  }
  if (Array.isArray(response?.categories)) {
    return response.categories;
  }
  return [];
};

export const normalizeCategoryOption = (category) => {
  if (!category || typeof category !== "object") {
    return null;
  }

  const id = String(category.id ?? category.ID ?? "").trim();
  const name = String(category.name ?? category.Name ?? "").trim();
  const rawStatus = category.status ?? category.Status;
  const status =
    rawStatus === undefined || rawStatus === null || String(rawStatus).trim() === ""
      ? "ACTIVE"
      : String(rawStatus).trim().toUpperCase();

  if (!id || !name) {
    return null;
  }

  return {
    id,
    name,
    status,
  };
};

export const normalizeActiveCategories = (responseOrList) => {
  const rawList = extractCategoriesPayload(responseOrList);
  const seenIds = new Set();
  const normalized = [];

  for (const item of rawList) {
    const option = normalizeCategoryOption(item);
    if (!option) {
      continue;
    }
    if (option.status !== "ACTIVE") {
      continue;
    }
    if (seenIds.has(option.id)) {
      continue;
    }
    seenIds.add(option.id);
    normalized.push(option);
  }

  return normalized;
};

export const findCategoryById = (categories, categoryId) => {
  const targetId = String(categoryId ?? "").trim();
  if (!targetId || !Array.isArray(categories)) {
    return null;
  }
  return (
    categories.find((category) => String(category?.id ?? category?.ID ?? "").trim() === targetId) ||
    null
  );
};

export const resolveCategorySelection = (
  categories,
  { categoryId = "", categoryName = "" } = {}
) => {
  if (!Array.isArray(categories) || categories.length === 0) {
    return null;
  }

  const trimmedId = String(categoryId ?? "").trim();
  if (trimmedId) {
    const byId = findCategoryById(categories, trimmedId);
    if (byId) {
      return {
        categoryId: byId.id ?? byId.ID,
        category: byId.name ?? byId.Name,
      };
    }
    return null;
  }

  const trimmedName = String(categoryName ?? "").trim().toLowerCase();
  if (!trimmedName) {
    return null;
  }

  const byName = categories.find(
    (category) => String(category?.name ?? category?.Name ?? "").trim().toLowerCase() === trimmedName
  );
  if (!byName) {
    return null;
  }

  return {
    categoryId: byName.id ?? byName.ID,
    category: byName.name ?? byName.Name,
  };
};
