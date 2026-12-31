import { useId, useState } from "react"
import { useForm } from "@tanstack/react-form"
import { RiShareLine } from "@remixicon/react"
import { LinkDelivery } from "@/components/share/link-delivery"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { FieldError } from "@/components/ui/field"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"

interface ShareDialogProps {
  /** Whether it is Shared now: the trigger and the switch show it. */
  shared: boolean
  /** The read-only link, shown while Shared. */
  link: string
  /** The current filters, when they differ from the whole list. */
  currentViewLink?: string
  /** Resource-specific disclosure shown before enabling sharing. */
  notice?: string
  onShare: () => void
  onUnshare: () => void
  /** A change is in flight: the switch is disabled. */
  pending?: boolean
  /** Why the last change failed, shown inline. */
  error?: string
}

/**
 * Turns sharing on or off and copies the link. Holds no data of its own: the
 * caller passes the state, links and callbacks, so the same dialog serves
 * a Shared Collection, Wishlist or Master Inventory.
 */
export function ShareDialog({
  shared,
  link,
  currentViewLink,
  notice,
  onShare,
  onUnshare,
  pending = false,
  error,
}: ShareDialogProps) {
  const [open, setOpen] = useState(false)
  const [confirmingOff, setConfirmingOff] = useState(false)
  const switchId = useId()
  const errorId = useId()
  // Sharing actions have no request body; link scope is the only draft value.
  const form = useForm({
    defaultValues: { currentView: true },
    onSubmit: () => {
      if (shared && confirmingOff && !pending) onUnshare()
    },
  })

  function handleOpenChange(next: boolean) {
    setOpen(next)
    setConfirmingOff(false)
    form.reset()
  }

  // Turning sharing off ends every link at once, so it asks first.
  function handleToggle(next: boolean) {
    if (next) {
      setConfirmingOff(false)
      onShare()
    } else setConfirmingOff(true)
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            className="h-auto min-h-11 whitespace-normal"
          >
            <RiShareLine data-icon="inline-start" />
            {shared ? "Shared" : "Share"}
          </Button>
        }
      />
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Share</DialogTitle>
          <DialogDescription>
            Share a read-only view. Turning sharing off ends every link.
            {currentViewLink && " Viewers can change or clear the filters."}
          </DialogDescription>
        </DialogHeader>

        {!shared && (
          <p className="text-sm">
            Your full name appears in the link and on the page.
          </p>
        )}
        {notice && <p className="text-sm">{notice}</p>}
        <div className="flex items-center justify-between gap-4">
          <Label htmlFor={switchId}>Anyone with the link can view</Label>
          <Switch
            id={switchId}
            checked={shared}
            disabled={pending}
            aria-describedby={error ? errorId : undefined}
            onCheckedChange={handleToggle}
          />
        </div>

        {shared && !confirmingOff && (
          <form.Field name="currentView">
            {(field) => {
              const currentView = field.state.value
              const selectedLink =
                currentView && currentViewLink ? currentViewLink : link
              return (
                <div className="flex flex-col gap-3">
                  {currentViewLink && (
                    <div
                      role="group"
                      aria-label="Link scope"
                      className="flex flex-wrap gap-2"
                      onBlur={field.handleBlur}
                    >
                      <Button
                        type="button"
                        variant={currentView ? "default" : "outline"}
                        className="min-h-11"
                        aria-pressed={currentView}
                        onClick={() => field.handleChange(true)}
                      >
                        Current view
                      </Button>
                      <Button
                        type="button"
                        variant={currentView ? "outline" : "default"}
                        className="min-h-11"
                        aria-pressed={!currentView}
                        onClick={() => field.handleChange(false)}
                      >
                        Whole list
                      </Button>
                    </div>
                  )}
                  <LinkDelivery
                    key={`${selectedLink}:${open}`}
                    link={selectedLink}
                  />
                </div>
              )
            }}
          </form.Field>
        )}

        {shared && confirmingOff && (
          <form
            aria-label="Stop sharing"
            className="flex flex-col gap-3"
            onSubmit={(event) => {
              event.preventDefault()
              void form.handleSubmit()
            }}
          >
            <p className="text-sm">
              Existing links will stop working. Sharing again makes a new link.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button type="submit" variant="destructive" disabled={pending}>
                Stop sharing
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={pending}
                onClick={() => setConfirmingOff(false)}
              >
                Keep sharing
              </Button>
            </div>
          </form>
        )}

        {error && <FieldError id={errorId}>{error}</FieldError>}
      </DialogContent>
    </Dialog>
  )
}
