import { useState } from "react"
import { ShareDialog } from "@/components/share/share-dialog"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import {
  useGetInventorySharing,
  useShareInventory,
  useUnshareInventory,
} from "@/generated/endpoints/inventory/inventory"
import { authLostHandled } from "@/lib/http"
import { NETWORK_ERROR } from "@/lib/collections"
import { stringifySharedCatalogSearch } from "@/lib/catalog-search"
import type { CatalogFilters } from "@/lib/catalog-search"

export function InventoryShare({ search = {} }: { search?: CatalogFilters }) {
  const [error, setError] = useState<string>()
  const state = useGetInventorySharing({
    query: { refetchOnMount: "always", gcTime: 0 },
    request: { cache: "no-store" },
  })
  const share = useShareInventory()
  const unshare = useUnshareInventory()
  const pending = state.isFetching || share.isPending || unshare.isPending
  const sharing = state.data?.status === 200 ? state.data.data.data : undefined

  if (!sharing || state.isError)
    return (
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" disabled>
          Share
        </Button>
        {!state.isFetching && (
          <FieldError>
            <div className="flex flex-wrap items-center gap-2">
              <p>Could not load sharing</p>
              <Button variant="outline" onClick={() => void state.refetch()}>
                Retry
              </Button>
            </div>
          </FieldError>
        )}
      </div>
    )

  function change(next: boolean) {
    setError(undefined)
    if (next)
      share.mutate(undefined, {
        onSuccess: async (response) => {
          if (authLostHandled(response)) return
          if (response.status === 200) await state.refetch()
          else
            setError(
              response.data.detail ?? "Could not share your Master Inventory."
            )
        },
        onError: () => setError(NETWORK_ERROR),
      })
    else
      unshare.mutate(undefined, {
        onSuccess: async (response) => {
          if (authLostHandled(response)) return
          if (response.status === 204) await state.refetch()
          else
            setError(
              response.data.detail ??
                "Could not stop sharing your Master Inventory."
            )
        },
        onError: () => setError(NETWORK_ERROR),
      })
  }

  const origin = window.location.origin
  const link = `${origin}/s/${sharing.profileSlug}/inventory/${sharing.slug}`
  const currentViewSearch = stringifySharedCatalogSearch(search)
  return (
    <ShareDialog
      shared={Boolean(sharing.slug)}
      link={link}
      currentViewLink={
        currentViewSearch ? `${link}${currentViewSearch}` : undefined
      }
      notice="Totals include private Collections and Trade Inbox. Collection names and locations stay hidden."
      pending={pending}
      error={error}
      onShare={() => change(true)}
      onUnshare={() => change(false)}
    />
  )
}
