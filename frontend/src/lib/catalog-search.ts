import { defaultStringifySearch } from "@tanstack/react-router"
import { z } from "zod"
import { SearchCatalogCardsQueryParams } from "@/generated/endpoints/catalog/catalog.zod"
import type { CatalogFacets, SeriesBrowseResult } from "@/generated/models"

// TanStack parses `?tag=2` to the number 2 and a legacy single-value URL
// `?rarityId=x` to a bare string; both normalize to string[] so old links keep working.
const multiValue = z.preprocess(
  (value) => (value == null ? undefined : [value].flat().map(String)),
  z.array(z.string()).optional()
)

// Derived from the generated params; `limit` is omitted (no page-size control).
export const catalogSearchSchema = SearchCatalogCardsQueryParams.omit({
  limit: true,
}).extend({
  expansionSetId: multiValue,
  rarityId: multiValue,
  category: multiValue,
  tag: multiValue,
})

// The infinite catalog search carries filters only: a stale `?page=` in an old
// link is stripped by the object schema, so it opens the first page.
export const catalogFilterSchema = catalogSearchSchema.omit({ page: true })

export type CatalogFilters = z.infer<typeof catalogFilterSchema>

// Shared links use visible filters, not Card lookups or pagination.
export const sharedCatalogFilterSchema = catalogFilterSchema.omit({
  cardId: true,
})

const sharedFilterText = z.union([z.string(), z.number()]).transform(String)
const sharedFilterValue = sharedFilterText.refine(
  (value) => value.trim().length > 0
)

/** Shared links keep usable values without rejecting the entire page. */
export const sharedCatalogSearchSchema = z
  .record(z.string(), z.unknown())
  .transform((input) => {
    const filters: z.infer<typeof sharedCatalogFilterSchema> = {
      name: undefined,
      localId: undefined,
      expansionSetId: undefined,
      rarityId: undefined,
      category: undefined,
      tag: undefined,
    }
    // The router can validate its normalized search again before rendering.
    let filtersRemoved = input.filtersRemoved === true
    for (const key of ["name", "localId"] as const) {
      if (input[key] === undefined) continue
      const text = sharedFilterText.safeParse(input[key])
      const parsed = sharedCatalogFilterSchema.safeParse({
        [key]: text.success ? text.data : input[key],
      })
      if (parsed.success) filters[key] = parsed.data[key]
      else filtersRemoved = true
    }
    for (const key of [
      "expansionSetId",
      "rarityId",
      "category",
      "tag",
    ] as const) {
      if (input[key] === undefined) continue
      const values = [input[key]].flat()
      const schema =
        key === "expansionSetId" || key === "rarityId"
          ? z.guid()
          : sharedFilterValue
      const valid = values.flatMap((value) => {
        const parsed = schema.safeParse(value)
        return parsed.success ? [parsed.data] : []
      })
      filtersRemoved ||= valid.length !== values.length || valid.length > 20
      if (valid.length) filters[key] = valid.slice(0, 20)
    }
    return { ...filters, filtersRemoved }
  })

export function hasActiveFilters(search: CatalogFilters) {
  return Boolean(
    search.name ||
    search.localId ||
    search.expansionSetId?.length ||
    search.rarityId?.length ||
    search.category?.length ||
    search.tag?.length
  )
}

/** The current-view search suffix, absent when the whole list is equivalent. */
export function stringifySharedCatalogSearch(search: CatalogFilters) {
  const filters = sharedCatalogFilterSchema.parse(search)
  return hasActiveFilters(filters) ? defaultStringifySearch(filters) : undefined
}

/**
 * What the filter panel shows a Guest in place of the facets endpoint, which is
 * locked to them: every Expansion Set, from the Series list, as the one filter
 * that stays open. Counts and the other filters need an account.
 */
export function guestFacets(
  browse: SeriesBrowseResult | undefined
): CatalogFacets | undefined {
  if (!browse) return undefined
  const grouped = (browse.series ?? []).flatMap((series) =>
    (series.expansionSets ?? []).map((set) => ({
      ...set,
      seriesId: series.id,
      available: true,
    }))
  )
  const ungrouped = (browse.ungroupedExpansionSets ?? []).map((set) => ({
    ...set,
    available: true,
  }))
  return {
    expansionSets: [...grouped, ...ungrouped],
    rarities: [],
    categories: [],
    tags: [],
  }
}
