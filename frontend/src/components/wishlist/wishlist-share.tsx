import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { RiShareLine } from "@remixicon/react"
import { ShareDialog } from "@/components/share/share-dialog"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import { useGetProfile } from "@/generated/endpoints/profile/profile"
import {
  useShareWishlist,
  useUnshareWishlist,
  useGetWishlist,
} from "@/generated/endpoints/wishlist/wishlist"
import { authLostHandled } from "@/lib/http"
import { NETWORK_ERROR } from "@/lib/collections"
import {
  invalidateSharedWishlist,
  stringifySharedWishlistSearch,
} from "@/lib/wishlist"
import type { WishlistFilters } from "@/lib/wishlist"

/**
 * The Share button in the Wishlist's header. Reads the shared flag from
 * GET /wishlist/meta and offers the Share dialog to toggle it. The button stays
 * disabled until that flag is known: it never offers to share on a state it
 * has no answer for, and a failed read says so inline with a way to read again.
 */
export function WishlistShare({ search = {} }: { search?: WishlistFilters }) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string>()
  const profile = useGetProfile()
  const wishlistMeta = useGetWishlist({
    query: { refetchOnMount: "always" },
  })
  const share = useShareWishlist()
  const unshare = useUnshareWishlist()

  const metaFailed =
    !wishlistMeta.isFetching &&
    (wishlistMeta.isError ||
      (wishlistMeta.data !== undefined && wishlistMeta.data.status !== 200))
  const profileFailed =
    !profile.isFetching &&
    (profile.isError ||
      (profile.data !== undefined && profile.data.status !== 200))
  const loadFailed = metaFailed || profileFailed
  const loaded = wishlistMeta.data && profile.data
  const shared =
    loaded && wishlistMeta.data.status === 200 && profile.data.status === 200
      ? wishlistMeta.data.data.data.shared
      : undefined
  const profileSlug =
    loaded && profile.data.status === 200
      ? profile.data.data.data.slug
      : undefined
  // Only consider the wishlist shared if we have both the profile and the meta flag.
  // Without a profile slug we cannot build the link, so the dialog cannot show it.
  const isShared = shared === true && profileSlug !== undefined
  const pending =
    share.isPending ||
    unshare.isPending ||
    wishlistMeta.isFetching ||
    profile.isFetching

  async function refresh() {
    await wishlistMeta.refetch()
    await profile.refetch()
    if (profileSlug) void invalidateSharedWishlist(queryClient, profileSlug)
  }

  if (loadFailed || shared === undefined)
    return (
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" disabled>
          <RiShareLine data-icon="inline-start" />
          Share
        </Button>
        {loadFailed && (
          <FieldError>
            <div className="flex flex-wrap items-center gap-2">
              <p>Could not load sharing</p>
              <Button
                variant="outline"
                size="sm"
                onClick={() => void refresh()}
              >
                Retry
              </Button>
            </div>
          </FieldError>
        )}
      </div>
    )

  // A share answers with the Slug (200), an unshare with no content (204);
  // either way the change shows once the flag is read again.
  function change(next: boolean) {
    setError(undefined)
    if (next)
      share.mutate(undefined, {
        onSuccess: async (response) => {
          if (authLostHandled(response)) return
          if (response.status === 200) await refresh()
          else
            setError(response.data.detail ?? "Could not share your Wishlist.")
        },
        onError: () => setError(NETWORK_ERROR),
      })
    else
      unshare.mutate(undefined, {
        onSuccess: async (response) => {
          if (authLostHandled(response)) return
          if (response.status === 204) await refresh()
          else
            setError(
              response.data.detail ?? "Could not stop sharing your Wishlist."
            )
        },
        onError: () => setError(NETWORK_ERROR),
      })
  }

  const link = `${window.location.origin}/s/${profileSlug}/wishlist`
  const currentViewSearch = stringifySharedWishlistSearch(search)

  return (
    <ShareDialog
      shared={isShared}
      link={link}
      currentViewLink={
        currentViewSearch ? `${link}${currentViewSearch}` : undefined
      }
      pending={pending}
      error={error}
      onShare={() => change(true)}
      onUnshare={() => change(false)}
    />
  )
}
