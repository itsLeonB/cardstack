import { useCallback, useRef, useState } from "react"
import { useForm, useStore } from "@tanstack/react-form"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import {
  createFileRoute,
  useLocation,
  useNavigate,
  useRouter,
} from "@tanstack/react-router"

import { InfiniteCardResults } from "@/components/catalog/infinite-card-results"
import { CatalogFilterPanel } from "@/components/catalog/filter-panel"
import { useTradeSessionGate } from "@/components/trade/use-trade-session-gate"
import { Breadcrumbs } from "@/components/layout/breadcrumbs"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { AddTradeItemBody } from "@/generated/endpoints/trades/trades.zod"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  quantityValidator,
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { catalogFilterSchema } from "@/lib/catalog-search"
import type { CatalogFilters } from "@/lib/catalog-search"
import {
  useInfiniteCardResultsProps,
  useInfiniteCatalogCards,
} from "@/lib/infinite-catalog-cards"
import { loadTradeForSession, useAddTradeItemAction } from "@/lib/trade-loader"
import { NOINDEX_META, pageHead } from "@/lib/site"
import { useIsGuest } from "@/lib/session"
import {
  useListCatalogFacets,
  useListCatalogSeries,
} from "@/generated/endpoints/catalog/catalog"
import { getListCollectionsQueryOptions } from "@/generated/endpoints/collections/collections"
import type { CardSummary } from "@/generated/models"

const TITLE = "Add a Card"
const LOCKED_MESSAGE = "trade items can only change while negotiating"
const MAX_QUANTITY = 2147483647

export const Route = createFileRoute("/trades_/$slug/add-item")({
  // Like the Trade detail page, the loader sends the Clerk token, which only
  // exists in the browser.
  ssr: false,
  validateSearch: catalogFilterSchema,
  loader: ({ context: { queryClient }, params }) =>
    loadTradeForSession(queryClient, params.slug),
  head: () => ({ meta: [...pageHead(TITLE).meta, NOINDEX_META] }),
  component: AddTradeItemPage,
})

function AddTradeItemPage() {
  const { slug } = Route.useParams()
  const { trade, sessionVersion } = Route.useLoaderData()
  const gate = useTradeSessionGate({ trade, sessionVersion, title: TITLE })
  if (gate || !trade || trade === "missing") return gate

  const canAddItem = trade.isParticipant && trade.status === "negotiating"

  return (
    <PageContainer variant="wide">
      <Breadcrumbs
        crumbs={[
          {
            label: "Trades",
            link: trade.isParticipant ? { to: "/trades" } : undefined,
          },
          {
            label: "Trade",
            link: { to: "/trades/$slug", params: { slug } },
          },
          { label: "Add a Card" },
        ]}
      />
      <PageHeader
        title={TITLE}
        description="Find a Card in the catalog, then choose the Collection it leaves and how many copies you offer."
      />
      {canAddItem ? (
        <TradeItemPicker key={`${sessionVersion}:${slug}`} slug={slug} />
      ) : (
        <p role="alert" className="text-sm text-destructive">
          {LOCKED_MESSAGE}
        </p>
      )}
    </PageContainer>
  )
}

function TradeItemPicker({ slug }: { slug: string }) {
  const search = Route.useSearch()
  const router = useRouter()
  const navigate = useNavigate({ from: Route.fullPath })
  const isGuest = useIsGuest()
  const href = useLocation({ select: (location) => location.href })

  const formElement = useRef<HTMLFormElement>(null)
  const [error, setError] = useState("")

  const seriesQuery = useListCatalogSeries()
  const facetsQuery = useListCatalogFacets(search, {
    query: { placeholderData: keepPreviousData, enabled: !isGuest },
  })
  const cardsQuery = useInfiniteCatalogCards(search)
  const cardResults = useInfiniteCardResultsProps(cardsQuery)
  const collectionsQuery = useQuery(getListCollectionsQueryOptions())
  const action = useAddTradeItemAction(slug, setError, () =>
    router.history.push(`/trades/${slug}`)
  )

  const form = useForm({
    defaultValues: {
      // SAFETY: the draft starts empty and only stores catalog Card results.
      card: null as CardSummary | null,
      sourceCollectionId: "",
      quantity: "1",
    },
    validationLogic: blurValidationLogic,
    onSubmit: ({ value }) => {
      if (action.pending || !value.card) return
      setError("")
      action.add(
        AddTradeItemBody.parse({
          cardId: value.card.id,
          sourceCollectionId: value.sourceCollectionId,
          quantity: Number(value.quantity),
        })
      )
    },
  })
  const selectedCard = useStore(form.store, (state) => state.values.card)

  const series =
    seriesQuery.data?.status === 200
      ? (seriesQuery.data.data.data.series ?? [])
      : []
  const facets =
    facetsQuery.data?.status === 200 ? facetsQuery.data.data.data : undefined
  const collections =
    collectionsQuery.data?.status === 200
      ? (collectionsQuery.data.data.data ?? [])
      : []
  const collectionsFailed =
    collectionsQuery.isError ||
    (collectionsQuery.data !== undefined &&
      collectionsQuery.data.status !== 200)

  async function updateSearch(patch: Partial<CatalogFilters>) {
    await navigate({ search: (prev) => ({ ...prev, ...patch }) })
    window.scrollTo({ top: 0, behavior: "instant" })
  }

  async function clearSearch() {
    await navigate({ search: {} })
    window.scrollTo({ top: 0, behavior: "instant" })
  }

  const renderControl = useCallback(
    (card: CardSummary) => (
      <Button
        type="button"
        size="sm"
        variant={selectedCard?.id === card.id ? "default" : "outline"}
        aria-label={`Offer ${card.name}, ${card.expansionSet.code} No. ${card.localId}`}
        aria-pressed={selectedCard?.id === card.id}
        disabled={action.pending}
        onClick={() => {
          form.setFieldValue("card", card)
          setError("")
        }}
      >
        {selectedCard?.id === card.id ? "Selected" : "Offer"}
      </Button>
    ),
    [selectedCard, action.pending, form]
  )

  return (
    <>
      <CatalogFilterPanel
        search={search}
        facets={facets}
        series={series}
        onChange={(patch) => void updateSearch(patch)}
        onClear={() => void clearSearch()}
        guest={isGuest}
        signInRedirect={href}
      />
      <form
        ref={formElement}
        aria-label="Offer a Card"
        noValidate
        className="flex flex-col gap-4"
        onSubmit={async (event) => {
          event.preventDefault()
          if (action.pending) return
          await submitValidatedForm(form)
          focusFirstInvalidField(formElement.current)
        }}
      >
        <form.Field
          name="card"
          validators={{
            onDynamic: ({ value }) =>
              // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
              AddTradeItemBody.shape.cardId.min(1).safeParse(value?.id).success
                ? undefined
                : { message: "Choose a Card from the search results." },
          }}
          listeners={{ onChange: revalidateBlurredField }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel id="picker-card-label">Card</FieldLabel>
              <div
                role="group"
                tabIndex={-1}
                aria-labelledby="picker-card-label"
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  !field.state.meta.isValid ? "picker-card-error" : undefined
                }
                className="rounded-lg aria-invalid:border aria-invalid:border-destructive"
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget))
                    field.handleBlur()
                }}
              >
                <InfiniteCardResults
                  {...cardResults}
                  emptyMessage="No cards match these filters."
                  guest={isGuest}
                  signInRedirect={href}
                  renderControl={renderControl}
                />
              </div>
              <FieldError
                id="picker-card-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <Card>
          <CardHeader>
            <CardTitle>
              <h2 className="text-lg">Offer a Card</h2>
            </CardTitle>
            {selectedCard && (
              <p className="text-sm text-muted-foreground">
                Chosen Card: {selectedCard.name}
              </p>
            )}
          </CardHeader>
          <CardContent>
            <FieldGroup className="grid gap-4 sm:grid-cols-2">
              <form.Field
                name="sourceCollectionId"
                validators={{
                  onDynamic: ({ value }) =>
                    // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
                    AddTradeItemBody.shape.sourceCollectionId
                      .min(1)
                      .safeParse(value).success
                      ? undefined
                      : { message: "Choose a source Collection." },
                }}
                listeners={{ onChange: revalidateBlurredField }}
              >
                {(field) => (
                  <Field data-invalid={!field.state.meta.isValid}>
                    <FieldLabel htmlFor="picker-collection">
                      Source Collection
                    </FieldLabel>
                    <Select
                      name={field.name}
                      value={field.state.value || null}
                      disabled={action.pending}
                      onValueChange={(value) => field.handleChange(value ?? "")}
                      items={[
                        { label: "Choose a Collection", value: null },
                        ...collections.map((collection) => ({
                          label: collection.title,
                          value: collection.id,
                        })),
                      ]}
                    >
                      <SelectTrigger
                        id="picker-collection"
                        className="min-h-11 w-full"
                        onBlur={field.handleBlur}
                        aria-invalid={!field.state.meta.isValid}
                        aria-describedby={
                          !field.state.meta.isValid
                            ? "picker-collection-error"
                            : undefined
                        }
                      >
                        <SelectValue placeholder="Choose a Collection" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          <SelectItem value={null}>
                            Choose a Collection
                          </SelectItem>
                          {collections.map((collection) => (
                            <SelectItem
                              key={collection.id}
                              value={collection.id}
                            >
                              {collection.title}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FieldError
                      id="picker-collection-error"
                      errors={field.state.meta.errors}
                    />
                    {collectionsQuery.data?.status === 200 &&
                      collections.length === 0 && (
                        <p className="text-sm text-muted-foreground">
                          Create a Collection before adding a Card.
                        </p>
                      )}
                  </Field>
                )}
              </form.Field>
              <form.Field
                name="quantity"
                validators={{
                  onDynamic: quantityValidator(
                    // The generated integer omits the API's positive int32 range.
                    // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
                    AddTradeItemBody.shape.quantity.min(1).max(MAX_QUANTITY),
                    MAX_QUANTITY
                  ),
                }}
                listeners={{ onChange: revalidateBlurredField }}
              >
                {(field) => (
                  <Field data-invalid={!field.state.meta.isValid}>
                    <FieldLabel htmlFor="picker-quantity">Quantity</FieldLabel>
                    <Input
                      id="picker-quantity"
                      name={field.name}
                      type="number"
                      min={1}
                      max={MAX_QUANTITY}
                      step={1}
                      inputMode="numeric"
                      className="min-h-11 text-foreground"
                      value={field.state.value}
                      disabled={action.pending}
                      aria-invalid={!field.state.meta.isValid}
                      aria-describedby={
                        !field.state.meta.isValid
                          ? "picker-quantity-error"
                          : undefined
                      }
                      onChange={(event) =>
                        field.handleChange(event.target.value)
                      }
                      onBlur={field.handleBlur}
                    />
                    <FieldError
                      id="picker-quantity-error"
                      errors={field.state.meta.errors}
                    />
                  </Field>
                )}
              </form.Field>
              {error && (
                <FieldError className="sm:col-span-2">{error}</FieldError>
              )}
              <Button
                type="submit"
                // Blur can move the button out from under the pointer before click.
                onMouseDown={(event) => {
                  if (event.button === 0) event.preventDefault()
                }}
                disabled={
                  action.pending ||
                  collectionsQuery.isPending ||
                  !collections.length
                }
                className="min-h-11 sm:col-span-2 sm:justify-self-start"
              >
                {action.pending ? "Adding..." : "Add Card"}
              </Button>
            </FieldGroup>
          </CardContent>
        </Card>
      </form>
      {collectionsFailed && (
        <div
          role="alert"
          className="flex flex-col items-start gap-2 text-sm text-destructive"
        >
          <p>Could not load your Collections.</p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void collectionsQuery.refetch()}
          >
            Retry Collections
          </Button>
        </div>
      )}
    </>
  )
}
