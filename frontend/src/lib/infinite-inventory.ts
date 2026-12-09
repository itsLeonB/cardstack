import { useSyncExternalStore } from "react"
import { keepPreviousData } from "@tanstack/react-query"
import { clerkAuth } from "@/lib/clerk-auth"
import {
  getListCollectionEntriesInfiniteQueryKey,
  listCollectionEntries,
  listMasterInventory,
  useListCollectionEntriesInfinite,
  useListMasterInventoryInfinite,
} from "@/generated/endpoints/inventory/inventory"
import {
  listSharedCollectionEntries,
  listSharedInventoryEntries,
  getListSharedInventoryEntriesInfiniteQueryKey,
  useListSharedCollectionEntriesInfinite,
  useListSharedInventoryEntriesInfinite,
} from "@/generated/endpoints/shared/shared"
import type { BinderSlotTarget, InventoryItem } from "@/generated/models"
import type { CatalogFilters } from "@/lib/catalog-search"
import { infinitePages, mergePages } from "@/lib/infinite-pages"
import type { CardList, ListPage } from "@/lib/infinite-pages"
import { readInSession, SessionChangedError } from "@/lib/session"

/** The endpoints allow 100 per page at most. */
export const INVENTORY_PAGE_SIZE = 100

/**
 * A card list plus the server's quantity for each loaded card. A plain record,
 * not a Map: `select` results keep their identity through structural sharing
 * only when they are plain objects, and effects key on that identity.
 */
export interface InventoryList extends CardList {
  quantities: Record<string, number>
  viewerNeededQuantities: Record<string, number>
  /** Where each binder Card sits, keyed by card id. */
  positions: Record<string, BinderSlotTarget[]>
}

export function mergeInventoryPages(
  pages: ListPage<InventoryItem>[]
): InventoryList {
  const { rows, total } = mergePages(pages, (item) => item.card.id)
  return {
    cards: rows.map((item) => item.card),
    total,
    quantities: Object.fromEntries(
      rows.map((item) => [item.card.id, item.quantity])
    ),
    viewerNeededQuantities: Object.fromEntries(
      rows.flatMap((item) =>
        item.viewerNeededQuantity !== undefined
          ? [[item.card.id, item.viewerNeededQuantity]]
          : []
      )
    ),
    // Only a binder's entries carry positions, so a plain list leaves this empty.
    positions: Object.fromEntries(
      rows.flatMap((item) =>
        item.positions?.length ? [[item.card.id, item.positions]] : []
      )
    ),
  }
}

/**
 * A Collection's entries, page after page. `gcTime: 0` + `refetchOnMount`: a
 * card taken to 0 stays on screen only until the user comes back, so no cached
 * list may be reused on return (back navigation therefore lands at the top).
 * Refocusing the tab counts as coming back, but not while edits are unsent or
 * saving (`canRefetchOnFocus`).
 */
export function useInfiniteCollectionEntries(
  collectionId: string,
  filters: CatalogFilters,
  canRefetchOnFocus: () => boolean,
  session?: { id: string | null; currentSessionId: () => string | null }
) {
  const params = { ...filters, limit: INVENTORY_PAGE_SIZE }
  const sessionQueryOptions = session
    ? {
        queryKey: [
          ...getListCollectionEntriesInfiniteQueryKey(collectionId, params),
          session.id,
        ],
        enabled:
          session.id !== null && session.currentSessionId() === session.id,
        retry: (failureCount: number, error: Error) =>
          !(error instanceof SessionChangedError) && failureCount < 3,
      }
    : {
        queryKey: getListCollectionEntriesInfiniteQueryKey(
          collectionId,
          params
        ),
      }
  return useListCollectionEntriesInfinite(collectionId, params, {
    query: {
      ...infinitePages((page, signal) => {
        const read = () =>
          listCollectionEntries(collectionId, { ...params, page }, { signal })
        if (!session) return read()
        if (!session.id) throw new SessionChangedError()
        return readInSession(session.id, session.currentSessionId, read)
      }, "Could not load this Collection's Cards."),
      ...sessionQueryOptions,
      gcTime: 0,
      refetchOnMount: "always",
      refetchOnWindowFocus: canRefetchOnFocus,
      placeholderData: session ? undefined : keepPreviousData,
      select: (data) => mergeInventoryPages(data.pages),
    },
  })
}

/**
 * A shared Collection's entries, page after page, for a Guest or any viewer.
 * Read-only, so nothing here patches or refetches on focus: the default cache
 * policy applies.
 */
export function useInfiniteSharedCollectionEntries(
  profileSlug: string,
  collectionSlug: string,
  filters: CatalogFilters
) {
  const params = { ...filters, limit: INVENTORY_PAGE_SIZE }
  return useListSharedCollectionEntriesInfinite(
    profileSlug,
    collectionSlug,
    params,
    {
      query: {
        ...infinitePages(
          (page, signal) =>
            listSharedCollectionEntries(
              profileSlug,
              collectionSlug,
              { ...params, page },
              { signal }
            ),
          "Could not load this Collection's Cards."
        ),
        placeholderData: keepPreviousData,
        select: (data) => mergeInventoryPages(data.pages),
      },
    }
  )
}

/** No retained pages on return: every read must check the revocable identity. */
export function useInfiniteSharedInventoryEntries(
  profileSlug: string,
  inventorySlug: string,
  filters: CatalogFilters = {},
  onMyWishlist = false
) {
  const sessionVersion = useSyncExternalStore(
    clerkAuth.subscribeSession,
    clerkAuth.currentSessionVersion,
    () => 0
  )
  const params = {
    ...filters,
    onMyWishlist: onMyWishlist || undefined,
    limit: INVENTORY_PAGE_SIZE,
  }
  return useListSharedInventoryEntriesInfinite(
    profileSlug,
    inventorySlug,
    params,
    {
      query: {
        ...infinitePages(async (page, signal) => {
          if (clerkAuth.currentSessionVersion() !== sessionVersion)
            throw new SessionChangedError()
          const response = await listSharedInventoryEntries(
            profileSlug,
            inventorySlug,
            { ...params, page },
            { signal, cache: "no-store" }
          )
          if (clerkAuth.currentSessionVersion() !== sessionVersion)
            throw new SessionChangedError()
          return response
        }, "Could not load this Master Inventory."),
        queryKey: [
          ...getListSharedInventoryEntriesInfiniteQueryKey(
            profileSlug,
            inventorySlug,
            params
          ),
          sessionVersion,
        ],
        retry: (failureCount, error) =>
          !(error instanceof SessionChangedError) && failureCount < 3,
        gcTime: 0,
        staleTime: 0,
        refetchOnMount: "always",
        select: (data) => mergeInventoryPages(data.pages),
      },
    }
  )
}

/**
 * The Master Inventory, page after page. It is read-only, so no zeroed tile
 * can reappear and the default `gcTime` stays: back navigation restores the
 * scroll position from the cached pages while `refetchOnMount` refreshes them.
 * Edits elsewhere invalidate it (`invalidateMasterInventory`), so a longer
 * `staleTime` spares the N sequential requests a tab refocus would cost.
 */
export function useInfiniteMasterInventory(filters: CatalogFilters) {
  const params = { ...filters, limit: INVENTORY_PAGE_SIZE }
  return useListMasterInventoryInfinite(params, {
    query: {
      ...infinitePages(
        (page, signal) => listMasterInventory({ ...params, page }, { signal }),
        "Could not load your inventory."
      ),
      refetchOnMount: "always",
      staleTime: 60_000,
      placeholderData: keepPreviousData,
      select: (data) => mergeInventoryPages(data.pages),
    },
  })
}
