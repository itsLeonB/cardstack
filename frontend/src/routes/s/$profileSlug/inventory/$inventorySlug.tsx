import { createFileRoute, useRouter } from "@tanstack/react-router"
import { getGetSharedInventoryQueryOptions } from "@/generated/endpoints/shared/shared"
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
  const shared = Route.useLoaderData()
  const router = useRouter()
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
  return <SharedInventoryList ownerName={shared.ownerName} />
}

function SharedInventoryList({ ownerName }: { ownerName: string }) {
  const { profileSlug, inventorySlug } = Route.useParams()
  const entries = useInfiniteSharedInventoryEntries(profileSlug, inventorySlug)
  const results = useInfiniteCardResultsProps(entries)
  const quantities = entries.data?.quantities ?? {}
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
        <InfiniteCardResults
          {...results}
          emptyMessage="This Master Inventory has no Cards yet."
          renderControl={(card) => (
            <p className="text-center text-sm">
              Quantity: {quantities[card.id] ?? 0}
            </p>
          )}
        />
      </section>
    </PageContainer>
  )
}
