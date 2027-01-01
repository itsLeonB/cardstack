import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import type { UseQueryResult } from "@tanstack/react-query"

export function CardLookupError({ retry }: { retry: () => void }) {
  return (
    <FieldError>
      Could not check whether this card exists.{" "}
      <Button type="button" variant="outline" onClick={retry}>
        Retry lookup
      </Button>
    </FieldError>
  )
}

export function OptionReadError({
  query,
  label,
}: {
  query: UseQueryResult<{ status: number }, unknown>
  label: string
}) {
  if (!query.isError && (!query.data || query.data.status === 200)) return null
  return (
    <FieldError>
      Could not load {label}.{" "}
      <Button
        type="button"
        variant="outline"
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        Retry {label}
      </Button>
    </FieldError>
  )
}
