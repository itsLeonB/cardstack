import { afterEach, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { MergeCardForm } from "./merge-card-form"

const asiaID = "01900000-0000-7000-8000-000000000001"
const collectorID = "01900000-0000-7000-8000-000000000002"

function json<T>(data: T, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { "content-type": "application/json" },
  })
}

function preview(overrides = {}) {
  return {
    preview_token: "current-evidence",
    survivor_id: asiaID,
    blocked_reasons: [],
    reference_counts: { inventory_entries: 0, slots: 0, source_records: 2 },
    cards: [
      {
        id: asiaID,
        name: "Asia energy",
        local_id: "G",
        created_by: "pokemon-asia",
      },
      {
        id: collectorID,
        name: "Collector energy",
        local_id: "101",
        created_by: "tcgcollector",
      },
    ],
    sources: [],
    ...overrides,
  }
}

function renderForm() {
  render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: {
            queries: { retry: false },
            mutations: { retry: false },
          },
        })
      }
    >
      <MergeCardForm />
    </QueryClientProvider>
  )
  fireEvent.change(screen.getByLabelText("First Card ID"), {
    target: { value: asiaID },
  })
  fireEvent.change(screen.getByLabelText("Second Card ID"), {
    target: { value: collectorID },
  })
}

it("shows evidence impacts and defers paid work without blocking another pair", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      const request = JSON.parse(String(init?.body))
      return json(
        preview({
          reference_counts: {
            scan_feedback: 2,
            card_embeddings: 3,
            embedding_batch_cards: 2,
          },
          blocked_reasons:
            request.card_b_id === collectorID
              ? ["Paid embedding work is unfinished or unresolved"]
              : [],
        })
      )
    })
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Paid embedding work is unfinished or unresolved")
  expect(
    screen.getByText(/Scan feedback keeps its owners and private photo links/)
  ).toBeTruthy()
  expect(
    screen.getByText(/Valid embeddings keep their image and model/)
  ).toBeTruthy()
  expect(screen.getByText("scan feedback")).toBeTruthy()
  expect(screen.getByText("embedding batch cards")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
  fireEvent.change(screen.getByLabelText("Second Card ID"), {
    target: { value: "01900000-0000-7000-8000-000000000003" },
  })
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByRole("button", { name: "Confirm merge" })
  expect(
    screen.queryByText("Paid embedding work is unfinished or unresolved")
  ).toBeNull()
})

it("requires a new preview after a stale confirmation and keeps the entered IDs", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).endsWith("/preview")) return json(preview())
      return new Response(
        JSON.stringify({ detail: "Preview is stale. Preview the pair again." }),
        { status: 409, headers: { "content-type": "application/json" } }
      )
    })
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Asia energy")
  fireEvent.click(screen.getByRole("checkbox", { name: /same printed design/ }))
  fireEvent.click(screen.getByRole("button", { name: "Confirm merge" }))
  await screen.findByText("Preview is stale. Preview the pair again.")
  expect(screen.getByLabelText<HTMLInputElement>("First Card ID").value).toBe(
    asiaID
  )
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Asia energy")
  expect(
    screen.getByRole<HTMLInputElement>("checkbox", {
      name: /same printed design/,
    }).checked
  ).toBe(false)
})

it("clears old evidence and consent when the pair changes", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json(preview()))
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Asia energy")
  fireEvent.click(screen.getByRole("checkbox", { name: /same printed design/ }))
  fireEvent.change(screen.getByLabelText("Second Card ID"), {
    target: { value: "01900000-0000-7000-8000-000000000003" },
  })
  expect(screen.queryByRole("region", { name: "Merge preview" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
})

it("shows blockers without a confirm action and previews the explicit survivor choice", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      const request = JSON.parse(String(init?.body))
      return json(
        request.survivor_id === collectorID
          ? preview({ survivor_id: collectorID })
          : preview({
              survivor_id: undefined,
              blocked_reasons: [
                "Choose the surviving Card.",
                "User references block this merge.",
              ],
            })
      )
    })
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("User references block this merge.")
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
  fireEvent.change(screen.getByLabelText("Surviving Card"), {
    target: { value: collectorID },
  })
  expect(screen.queryByText("User references block this merge.")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Survives")
  expect(
    screen
      .getByRole("button", { name: "Confirm merge" })
      .hasAttribute("disabled")
  ).toBe(true)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it("requires a same-print check after preview before sending confirmation", async () => {
  let confirmed = false
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).endsWith("/preview")) return json(preview())
      expect(JSON.parse(String(init?.body))).toEqual({
        card_a_id: asiaID,
        card_b_id: collectorID,
        preview_token: "current-evidence",
        same_print_confirmed: true,
      })
      confirmed = true
      return json({
        survivor_id: asiaID,
        retired_id: collectorID,
        repair_id: "repair-1",
      })
    })
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Asia energy")
  const confirm = screen.getByRole("button", { name: "Confirm merge" })
  expect(confirm.hasAttribute("disabled")).toBe(true)
  expect(confirmed).toBe(false)
  fireEvent.click(screen.getByRole("checkbox", { name: /same printed design/ }))
  fireEvent.click(confirm)
  await screen.findByText(/Merge saved/)
  expect(confirmed).toBe(true)
  expect(screen.getByText(/repair-1/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
})
