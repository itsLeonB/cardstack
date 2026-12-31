import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"

export function SaveActions({
  save,
  label,
  onClose,
}: {
  save: {
    busy: boolean
    blocked: boolean
    locked: boolean
    conflict: boolean
    error: string
    retry: () => Promise<void>
    discard: (onDiscard: () => void) => void
  }
  label: string
  onClose: () => void
}) {
  return (
    <>
      <FieldError>{save.error}</FieldError>
      {save.conflict && (
        <Button
          type="button"
          variant="outline"
          onClick={() => save.discard(onClose)}
        >
          Discard draft
        </Button>
      )}
      <div className="flex flex-wrap gap-3">
        <Button
          type={save.locked ? "button" : "submit"}
          onClick={save.locked ? () => void save.retry() : undefined}
          disabled={save.busy || save.blocked || save.conflict}
        >
          {save.busy ? "Saving…" : save.locked ? "Retry save" : label}
        </Button>
        <Button type="button" variant="outline" onClick={onClose}>
          Back to Events
        </Button>
      </div>
    </>
  )
}
