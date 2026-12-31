import { useId, useState } from "react"
import { FieldError } from "@/components/ui/field"
import { RiShareLine } from "@remixicon/react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

export function LinkDelivery({
  link,
  label = "Share link",
}: {
  link: string
  label?: string
}) {
  const [outcome, setOutcome] = useState<
    "copied" | "copy-error" | "share-error"
  >()
  const [copyFailureCount, setCopyFailureCount] = useState(0)
  const errorId = useId()
  const canShare = Boolean(globalThis.navigator?.share)
  const error =
    outcome === "copy-error"
      ? `Could not copy the link. Select it and copy it by hand. Attempt ${copyFailureCount}.`
      : outcome === "share-error"
        ? "Could not share the link. You can copy it or select it and copy it by hand."
        : undefined

  async function copyLink() {
    setOutcome(undefined)
    try {
      if (!navigator.clipboard?.writeText)
        throw new Error("Clipboard unavailable")
      await navigator.clipboard.writeText(link)
      setCopyFailureCount(0)
      setOutcome("copied")
    } catch {
      setCopyFailureCount((count) => count + 1)
      setOutcome("copy-error")
    }
  }

  async function shareLink() {
    setOutcome(undefined)
    try {
      await navigator.share({ url: link })
    } catch (cause) {
      if (cause instanceof DOMException && cause.name === "AbortError") return
      setOutcome("share-error")
    }
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        <Input
          readOnly
          aria-label={label}
          value={link}
          aria-describedby={error ? errorId : undefined}
        />
        <Button
          type="button"
          variant="outline"
          className="min-h-11"
          onClick={() => void copyLink()}
        >
          Copy
        </Button>
        {canShare && (
          <Button
            type="button"
            variant="outline"
            className="min-h-11"
            onClick={() => void shareLink()}
          >
            <RiShareLine data-icon="inline-start" />
            Share…
          </Button>
        )}
      </div>
      <p role="status" aria-live="polite" className="text-sm">
        {outcome === "copied" ? "Copied" : ""}
      </p>
      {error && <FieldError id={errorId}>{error}</FieldError>}
    </div>
  )
}
