import { QueryClient } from "@tanstack/react-query"
import { expect, it } from "vitest"
import { defaultParseSearch } from "@tanstack/react-router"
import {
  invalidateWishlist,
  sharedWishlistSearchSchema,
  stringifySharedWishlistSearch,
} from "./wishlist"
import type { WishlistFilters } from "./wishlist"
import {
  getListWishlistFacetsQueryKey,
  getListWishlistInfiniteQueryKey,
  getListWishlistQueryKey,
} from "@/generated/endpoints/wishlist/wishlist"

it.each(["all", "needed", "fulfilled"] as const)(
  "opens a copied Wishlist with owner-relative status %s, not recipient holdings",
  (status) => {
    const search = {
      name: "Pika & friends",
      localId: "025",
      status,
      viewerFilter: "have" as const,
      cardId: ["private-card"],
      page: 9,
    }
    const copied = stringifySharedWishlistSearch(search)
    expect(copied).toBeTruthy()
    const parsed = defaultParseSearch(copied!)
    const { status: copiedStatus, ...filters } = parsed
    expect(filters).toEqual({ name: "Pika & friends", localId: "025" })
    expect(copiedStatus).toBe(status === "all" ? undefined : status)
    expect(sharedWishlistSearchSchema.parse(parsed)).toMatchObject({
      name: "Pika & friends",
      localId: "025",
      status,
      viewerFilter: undefined,
      filtersRemoved: false,
    })
  }
)

it.each<WishlistFilters>([
  {},
  { status: "all" },
  { viewerFilter: "have", cardId: ["private-card"] },
])("offers no owner-filtered link for %j", (search) => {
  expect(stringifySharedWishlistSearch(search)).toBeUndefined()
})

// Real keys in a real cache: adding a Card from the catalog must refresh every
// shape of the Wishlist's data, including the lookup a catalog result reads.
it("invalidates the infinite list, the plain list and the facets", () => {
  const client = new QueryClient()
  const keys = [
    getListWishlistInfiniteQueryKey({ status: "all", limit: 60 }),
    getListWishlistQueryKey({ cardId: ["card-1"], limit: 1 }),
    getListWishlistFacetsQueryKey({ status: "all" }),
  ]
  for (const key of keys) client.setQueryData(key, {})

  invalidateWishlist(client)

  for (const key of keys)
    expect(client.getQueryState(key)?.isInvalidated).toBe(true)
})
