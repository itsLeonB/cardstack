import { useState, useSyncExternalStore } from "react"
import { createFileRoute, useNavigate, useRouter } from "@tanstack/react-router"
import {
  getProfile,
  getGetProfileQueryKey,
  useGetProfile,
} from "@/generated/endpoints/profile/profile"
import { clerkAuth } from "@/lib/clerk-auth"
import { readInSession, SessionChangedError, useSession } from "@/lib/session"
import { CatalogFilterPanel } from "@/components/catalog/filter-panel"
import {
  sharedCatalogSearchSchema,
  hasActiveFilters,
} from "@/lib/catalog-search"
import type { CatalogFilters } from "@/lib/catalog-search"
import {
  getGetSharedInventoryQueryOptions,
  useListSharedInventoryFacets,
} from "@/generated/endpoints/shared/shared"
import { useListCatalogSeries } from "@/generated/endpoints/catalog/catalog"
import { Button } from "@/components/ui/button"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { NotFoundView } from "@/components/layout/not-found"
import { InfiniteCardResults } from "@/components/catalog/infinite-card-results"
import { useInfiniteSharedInventoryEntries } from "@/lib/infinite-inventory"
import { useInfiniteCardResultsProps } from "@/lib/infinite-catalog-cards"
import { NOINDEX_META, pageHead } from "@/lib/site"

export const Route = createFileRoute(
  "/s/$profileSlug/inventory/$inventorySlug"
)({
  validateSearch: sharedCatalogSearchSchema,
  staleTime: 0,
  gcTime: 0,
  headers: () => ({
    "Cache-Control": "private, no-store",
    "X-Robots-Tag": "noindex, nofollow",
  }),
  loader: async ({ context: { queryClient }, params }) => {
    const response = await queryClient.fetchQuery({
      ...getGetSharedInventoryQueryOptions(
        params.profileSlug,
        params.inventorySlug,
        {
          request: { cache: "no-store" },
        }
      ),
      staleTime: 0,
      gcTime: 0,
    })
    if (response.status === 404) return "missing" as const
    return response.status === 200 ? response.data.data : null
  },
  head: ({ loaderData }) => ({
    meta: [
      ...pageHead(
        loaderData === "missing"
          ? "Inventory not found"
          : "Shared Master Inventory"
      ).meta,
      NOINDEX_META,
    ],
  }),
  component: SharedInventoryPage,
})

function SharedInventoryPage() {
  const { profileSlug, inventorySlug } = Route.useParams()
  const shared = Route.useLoaderData()
  const router = useRouter()
  const sessionVersion = useSyncExternalStore(
    clerkAuth.subscribeSession,
    clerkAuth.currentSessionVersion,
    () => 0
  )
  if (shared === "missing") return <NotFoundView resource="Master Inventory" />
  if (!shared)
    return (
      <PageContainer>
        <PageHeader title="Master Inventory" />
        <p role="alert">Could not load this Master Inventory.</p>
        <Button variant="outline" onClick={() => void router.invalidate()}>
          Retry
        </Button>
      </PageContainer>
    )
  return (
    <SharedInventoryList
      key={`${profileSlug}/${inventorySlug}/${sessionVersion}`}
      ownerName={shared.ownerName}
      sessionVersion={sessionVersion}
    />
  )
}

function SharedInventoryList({
  ownerName,
  sessionVersion,
}: {
  ownerName: string
  sessionVersion: number
}) {
  const { profileSlug, inventorySlug } = Route.useParams()
  const { isAuthenticated } = useSession()
  const [onMyWishlist, setOnMyWishlist] = useState(false)
  const profile = useGetProfile({
    query: {
      queryKey: [...getGetProfileQueryKey(), sessionVersion],
      enabled: isAuthenticated,
      retry: (failureCount, error) =>
        !(error instanceof SessionChangedError) && failureCount < 3,
      queryFn: ({ signal }) =>
        readInSession(sessionVersion, clerkAuth.currentSessionVersion, () =>
          getProfile({ signal, cache: "no-store" })
        ),
    },
  })
  const showComparison =
    isAuthenticated &&
    clerkAuth.currentSessionVersion() === sessionVersion &&
    profile.data?.status === 200 &&
    profile.data.data.data.slug !== profileSlug
  const filteringWishlist = showComparison && onMyWishlist
  // Strip unknown URL values before making API requests.
  const { filtersRemoved, ...search } = sharedCatalogSearchSchema.parse(
    Route.useSearch()
  )
  const navigate = useNavigate({ from: Route.fullPath })
  async function changeSearch(next: CatalogFilters) {
    await navigate({ search: next })
    window.scrollTo({ top: 0, behavior: "instant" })
  }
  const entries = useInfiniteSharedInventoryEntries(
    profileSlug,
    inventorySlug,
    search,
    filteringWishlist
  )
  const results = useInfiniteCardResultsProps(entries)
  const quantities = entries.data?.quantities ?? {}
  const facetsQuery = useListSharedInventoryFacets(
    profileSlug,
    inventorySlug,
    search,
    {
      query: { staleTime: 0, gcTime: 0, refetchOnMount: "always" },
      request: { cache: "no-store" },
    }
  )
  const seriesQuery = useListCatalogSeries()
  const facets =
    facetsQuery.data?.status === 200 ? facetsQuery.data.data.data : undefined
  const series =
    seriesQuery.data?.status === 200
      ? (seriesQuery.data.data.data?.series ?? [])
      : []
  return (
    <PageContainer>
      <PageHeader
        title="Master Inventory"
        description={<p>Shared by {ownerName}</p>}
      />
      <section
        className="flex flex-col gap-6"
        aria-label="Master Inventory contents"
      >
        {filtersRemoved && (
          <p role="status" className="text-sm">
            Some filters were removed because they could not be used.
          </p>
        )}
        <CatalogFilterPanel
          search={search}
          facets={facets}
          series={series}
          onChange={(patch) => void changeSearch({ ...search, ...patch })}
          onClear={() => void changeSearch({})}
        />
        {showComparison && (
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              aria-pressed={filteringWishlist}
              onClick={() => setOnMyWishlist(!onMyWishlist)}
            >
              On my Wishlist
            </Button>
            {filteringWishlist && (
              <Button variant="ghost" onClick={() => setOnMyWishlist(false)}>
                Clear Wishlist filter
              </Button>
            )}
          </div>
        )}
        <InfiniteCardResults
          {...results}
          emptyMessage={
            filteringWishlist
              ? "No Cards match your unmet Wishlist wants."
              : hasActiveFilters(search)
                ? "No Cards in this Master Inventory match these filters."
                : "This Master Inventory has no Cards yet."
          }
          renderControl={(card) => {
            const needed = entries.data?.viewerNeededQuantities[card.id] ?? 0
            return (
              <div className="flex flex-col gap-1">
                <p className="text-center text-sm">
                  Quantity: {quantities[card.id] ?? 0}
                </p>
                {showComparison && needed > 0 && (
                  <p className="text-center text-xs font-medium">
                    You need {needed}
                  </p>
                )}
              </div>
            )
          }}
        />
        {results.isError &&
          !results.loginRequired &&
          results.cards.length === 0 && (
            <Button
              type="button"
              variant="outline"
              disabled={entries.isFetching}
              onClick={() => void entries.refetch()}
            >
              Retry
            </Button>
          )}
      </section>
    </PageContainer>
  )
}
