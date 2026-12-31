import { useEffect, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { Field, FieldError, FieldGroup } from "@/components/ui/field"
import { MoveCollectionEntriesBody } from "@/generated/endpoints/inventory/inventory.zod"
import {
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import { useAuth } from "@clerk/react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { createFileRoute, useNavigate } from "@tanstack/react-router"

import { InfiniteCardResults } from "@/components/catalog/infinite-card-results"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import {
  getCollection,
  getGetCollectionQueryKey,
  getGetCollectionQueryOptions,
  useListCollections,
} from "@/generated/endpoints/collections/collections"
import { useMoveCollectionEntries } from "@/generated/endpoints/inventory/inventory"
import { useInfiniteCardResultsProps } from "@/lib/infinite-catalog-cards"
import { useInfiniteCollectionEntries } from "@/lib/infinite-inventory"
import { clerkAuth } from "@/lib/clerk-auth"
import { SessionChangedError, readInSession } from "@/lib/session"
import { pageHead } from "@/lib/site"
import { invalidateMasterInventory } from "@/lib/master-inventory"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  invalidateCollectionEntries,
  invalidateCollectionCounts,
} from "@/lib/collections"

export const Route = createFileRoute(
  "/_authenticated/trade-inboxes/$collectionId"
)({
  ssr: false,
  head: () => pageHead("Trade Inbox"),
  component: TradeInboxPage,
})

function TradeInboxPage() {
  const { collectionId } = Route.useParams()
  const { sessionId: clerkSessionId } = useAuth()
  const sessionId = clerkSessionId ?? null
  const currentSessionId = () => clerkAuth.currentSessionId()
  const isCurrentSession = () =>
    sessionId !== null && currentSessionId() === sessionId
  const queryClient = useQueryClient()
  const collectionQuery = useQuery(
    getGetCollectionQueryOptions(collectionId, {
      query: {
        queryKey: [...getGetCollectionQueryKey(collectionId), sessionId],
        enabled: isCurrentSession(),
        gcTime: 0,
        retry: (failureCount, error) =>
          !(error instanceof SessionChangedError) && failureCount < 3,
        queryFn: ({ signal }) => {
          if (!sessionId) throw new SessionChangedError()
          return readInSession(sessionId, currentSessionId, () =>
            getCollection(collectionId, { signal })
          )
        },
      },
    })
  )
  const entriesQuery = useInfiniteCollectionEntries(
    collectionId,
    {},
    () => true,
    { id: sessionId, currentSessionId }
  )
  const results = useInfiniteCardResultsProps(entriesQuery)
  const collection =
    isCurrentSession() && collectionQuery.data?.status === 200
      ? collectionQuery.data.data.data
      : undefined
  const collectionError = isCurrentSession()
    ? collectionQuery.data?.status !== undefined &&
      collectionQuery.data.status !== 200
      ? collectionQuery.data.data.detail
      : collectionQuery.error?.detail
    : undefined

  const collectionsQuery = useListCollections({
    query: { enabled: isCurrentSession() },
  })
  const collections =
    collectionsQuery.data?.status === 200
      ? (collectionsQuery.data.data.data ?? []).filter(
          (c) => c.id !== collectionId && !c.binder
        )
      : []
  const move = useMoveCollectionEntries()
  const [filingCard, setFilingCard] = useState<string | null>(null)
  const [filing, setFiling] = useState(false)
  const [fileError, setFileError] = useState<string | null>(null)
  const [completed, setCompleted] = useState(false)
  const navigate = useNavigate()

  const formElement = useRef<HTMLFormElement>(null)
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: fields } = MoveCollectionEntriesBody
  const form = useForm({
    defaultValues: { destinationId: "" },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    listeners: { onChange: () => setFileError(null) },
    onSubmitInvalid: () => {
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus()
    },
    onSubmit: async ({ value }) => {
      if (!filing) await fileCard(value.destinationId)
    },
  })
  const selectedDestinationId = useStore(
    form.store,
    (state) => state.values.destinationId
  )
  useEffect(() => {
    if (filingCard && !selectedDestinationId && collections.length > 0) {
      form.setFieldValue("destinationId", collections[0].id)
    }
  }, [filingCard, selectedDestinationId, collections, form])

  async function fileCard(destinationId: string) {
    if (!filingCard || !destinationId) return
    setFiling(true)
    setFileError(null)
    try {
      const response = await move.mutateAsync({
        id: collectionId,
        data: MoveCollectionEntriesBody.parse({
          cardIds: [filingCard],
          destinationId,
        }),
      })
      if (response.status === 200) {
        invalidateMasterInventory(queryClient)
        invalidateCollectionEntries(queryClient, collectionId)
        invalidateCollectionCounts(queryClient, collectionId)
        invalidateCollectionEntries(queryClient, destinationId)
        invalidateCollectionCounts(queryClient, destinationId)
        setFilingCard(null)
        form.reset()
        const refreshed = await collectionQuery.refetch()
        if (!refreshed.isError && refreshed.data?.status === 404) {
          setCompleted(true)
          return
        }
        void entriesQuery.refetch()
        return
      }
      setFileError("Could not file this card.")
    } catch {
      setFileError("Could not file this card.")
    } finally {
      setFiling(false)
    }
  }

  if (completed) {
    return (
      <PageContainer>
        <PageHeader title="Trade Inbox filed" />
        <p className="text-sm">
          All cards have been filed. This Trade Inbox is now empty.
        </p>
        <Button onClick={() => void navigate({ to: "/collections" })}>
          Back to Collections
        </Button>
      </PageContainer>
    )
  }

  return (
    <PageContainer>
      <PageHeader
        title={collection?.title ?? "Trade Inbox"}
        description="Cards received in this Trade. File them into one of your Collections."
      />
      {(collectionQuery.isError || collectionError) && (
        <div role="alert" className="space-y-2 text-sm text-destructive">
          <p>{collectionError ?? "Could not load this Trade Inbox."}</p>
          <Button
            variant="outline"
            onClick={() => void collectionQuery.refetch()}
          >
            Retry
          </Button>
        </div>
      )}
      <InfiniteCardResults
        {...results}
        cards={isCurrentSession() ? results.cards : []}
        total={isCurrentSession() ? results.total : 0}
        isPending={!isCurrentSession() || results.isPending}
        isError={isCurrentSession() && results.isError}
        errorMessage={isCurrentSession() ? results.errorMessage : undefined}
        hasNextPage={isCurrentSession() && results.hasNextPage}
        isFetching={!isCurrentSession() || results.isFetching}
        emptyMessage="No cards are in this Trade Inbox."
        renderControl={(card) => {
          const quantity = entriesQuery.data?.quantities[card.id] ?? 0
          return (
            <div className="flex items-center gap-2">
              <p className="text-sm" aria-label={`${quantity} copies`}>
                Quantity: {quantity}
              </p>
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setFilingCard(card.id)
                  form.reset({ destinationId: collections[0]?.id ?? "" })
                  setFileError(null)
                }}
              >
                File
              </Button>
            </div>
          )
        }}
      />
      {isCurrentSession() && entriesQuery.isError && (
        <Button
          variant="outline"
          disabled={entriesQuery.isFetching}
          onClick={() =>
            void (entriesQuery.isFetchNextPageError
              ? entriesQuery.fetchNextPage()
              : entriesQuery.refetch())
          }
        >
          Retry
        </Button>
      )}

      <Dialog
        open={filingCard !== null}
        onOpenChange={(open) => {
          if (!open) setFilingCard(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>File card</DialogTitle>
            <DialogDescription>
              Choose the Collection to file this card into.
            </DialogDescription>
          </DialogHeader>
          <form
            ref={formElement}
            noValidate
            onSubmit={(event) => {
              event.preventDefault()
              if (!filing) void submitValidatedForm(form)
            }}
          >
            <FieldGroup>
              <form.Field
                name="destinationId"
                validators={{
                  onDynamic: fields.destinationId.min(
                    1,
                    "Choose a Collection."
                  ),
                }}
                listeners={{ onChange: revalidateBlurredField }}
              >
                {(field) => (
                  <Field data-invalid={!field.state.meta.isValid}>
                    <Select
                      value={
                        field.state.value === "" ? null : field.state.value
                      }
                      onValueChange={(value) => field.handleChange(value ?? "")}
                      disabled={filing}
                      items={collections.map((c) => ({
                        label: c.title,
                        value: c.id,
                      }))}
                    >
                      <SelectTrigger
                        className="w-full"
                        aria-label="Destination Collection"
                        onBlur={field.handleBlur}
                        aria-invalid={!field.state.meta.isValid}
                        aria-describedby={
                          field.state.meta.isValid
                            ? undefined
                            : "filing-destination-error"
                        }
                      >
                        <SelectValue placeholder="Choose a Collection" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          {collections.map((c) => (
                            <SelectItem key={c.id} value={c.id}>
                              {c.title}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FieldError
                      id="filing-destination-error"
                      errors={field.state.meta.errors}
                    />
                  </Field>
                )}
              </form.Field>
              {fileError && (
                <p role="alert" className="text-sm text-destructive">
                  {fileError}
                </p>
              )}
              <Button type="submit" disabled={filing}>
                {filing ? "Filing…" : "File"}
              </Button>
            </FieldGroup>
          </form>
        </DialogContent>
      </Dialog>
    </PageContainer>
  )
}
