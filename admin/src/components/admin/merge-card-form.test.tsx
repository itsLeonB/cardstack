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

function renderForm(fill = true) {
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
  if (!fill) return
  fireEvent.change(screen.getByLabelText("First Card ID"), {
    target: { value: asiaID },
  })
  fireEvent.change(screen.getByLabelText("Second Card ID"), {
    target: { value: collectorID },
  })
}

it("validates identifiers on blur and submit and clears errors during correction", async () => {
  const fetch = vi.fn()
  vi.stubGlobal("fetch", fetch)
  renderForm(false)
  const first = screen.getByLabelText("First Card ID")
  const second = screen.getByLabelText("Second Card ID")
  expect(first.getAttribute("aria-invalid")).not.toBe("true")
  fireEvent.blur(first)
  const error = (await screen.findByText("First Card ID is required.")).closest(
    '[role="alert"]'
  )!
  expect(first.getAttribute("aria-invalid")).toBe("true")
  expect(first.getAttribute("aria-describedby")).toBe(error.id)
  expect(error.querySelector("svg")).not.toBeNull()
  fireEvent.change(first, { target: { value: asiaID } })
  await vi.waitFor(() =>
    expect(first.getAttribute("aria-invalid")).toBe("false")
  )
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Second Card ID is required.")
  expect(document.activeElement).toBe(second)
  expect(fetch).not.toHaveBeenCalled()
})

it("rejects the same Card twice and updates the error when the first ID changes", async () => {
  const fetch = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) =>
    json(preview())
  )
  vi.stubGlobal("fetch", fetch)
  renderForm()
  const first = screen.getByLabelText("First Card ID")
  const second = screen.getByLabelText("Second Card ID")
  fireEvent.change(second, { target: { value: "  " + asiaID + "  " } })
  fireEvent.blur(second)
  await screen.findByText("Choose two different Cards.")
  expect(second.getAttribute("aria-invalid")).toBe("true")
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  expect(fetch).not.toHaveBeenCalled()
  fireEvent.change(first, { target: { value: collectorID } })
  await vi.waitFor(() =>
    expect(second.getAttribute("aria-invalid")).toBe("false")
  )
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByRole("region", { name: "Merge preview" })
  expect(JSON.parse(String(fetch.mock.calls[0]?.[1]?.body))).toEqual({
    card_a_id: collectorID,
    card_b_id: asiaID,
  })
})

it("keeps exact IDs after a failed preview and allows a corrected retry", async () => {
  const requests: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      requests.push(JSON.parse(String(init?.body)))
      if (requests.length === 1) throw new TypeError("Failed to fetch")
      return json(preview())
    })
  )
  renderForm()
  fireEvent.change(screen.getByLabelText("First Card ID"), {
    target: { value: " " + asiaID + " " },
  })
  fireEvent.change(screen.getByLabelText("Surviving Card"), {
    target: { value: collectorID },
  })
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Could not preview the merge. Try again.")
  expect(screen.getAllByRole("alert")).toHaveLength(1)
  expect(screen.getByLabelText<HTMLInputElement>("First Card ID").value).toBe(
    " " + asiaID + " "
  )
  expect(screen.getByLabelText<HTMLSelectElement>("Surviving Card").value).toBe(
    collectorID
  )
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByRole("region", { name: "Merge preview" })
  expect(screen.queryByRole("alert")).toBeNull()
  expect(requests).toEqual([
    { card_a_id: asiaID, card_b_id: collectorID, survivor_id: collectorID },
    { card_a_id: asiaID, card_b_id: collectorID, survivor_id: collectorID },
  ])
})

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
  const blocked = await screen.findByText(
    "Paid embedding work is unfinished or unresolved"
  )
  const alert = screen.getByRole("alert")
  expect(alert.contains(blocked)).toBe(true)
  expect(alert.querySelector("svg")).not.toBeNull()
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

it.each(["stale", "forbidden", "network"])(
  "requires a new preview after %s rejection and keeps the entered IDs",
  async (failure) => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).endsWith("/preview")) return json(preview())
        if (failure === "network") throw new TypeError("Failed to fetch")
        return new Response(
          JSON.stringify({
            detail:
              failure === "stale"
                ? "Preview is stale. Preview the pair again."
                : "Admin access required.",
          }),
          {
            status: failure === "stale" ? 409 : 403,
            headers: { "content-type": "application/json" },
          }
        )
      })
    )
    renderForm()
    fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
    await screen.findByText("Asia energy")
    fireEvent.click(
      screen.getByRole("checkbox", { name: /same printed design/ })
    )
    fireEvent.click(screen.getByRole("button", { name: "Confirm merge" }))
    await screen.findByText(
      failure === "network"
        ? "Could not merge. Preview the pair again."
        : failure === "stale"
          ? "Preview is stale. Preview the pair again."
          : "Admin access required."
    )
    expect(screen.getAllByRole("alert")).toHaveLength(1)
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
  }
)

it.each([
  ["First Card ID", "01900000-0000-7000-8000-000000000003"],
  ["Second Card ID", "01900000-0000-7000-8000-000000000003"],
  ["Surviving Card", collectorID],
  ["First Card ID", " " + asiaID],
])(
  "clears old evidence and consent when %s changes to %s",
  async (label, value) => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json(preview()))
    )
    renderForm()
    fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
    await screen.findByText("Asia energy")
    fireEvent.click(
      screen.getByRole("checkbox", { name: /same printed design/ })
    )
    fireEvent.change(screen.getByLabelText(label), { target: { value } })
    expect(screen.queryByRole("region", { name: "Merge preview" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
    const consent = await screen.findByRole<HTMLInputElement>("checkbox", {
      name: /same printed design/,
    })
    expect(consent.checked).toBe(false)
    expect(
      screen
        .getByRole("button", { name: "Confirm merge" })
        .hasAttribute("disabled")
    ).toBe(true)
  }
)

it("ignores an in-flight preview after its exact inputs change", async () => {
  let finish!: (response: Response) => void
  vi.stubGlobal(
    "fetch",
    vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          finish = resolve
        })
    )
  )
  renderForm()
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByRole("button", { name: "Checking merge..." })
  // A queued input event must not restore a preview for its old values.
  fireEvent.change(screen.getByLabelText("First Card ID"), {
    target: { value: " " + asiaID },
  })
  finish(json(preview()))
  await screen.findByRole("button", { name: "Preview merge" })
  expect(screen.queryByRole("region", { name: "Merge preview" })).toBeNull()
  expect(screen.queryByRole("checkbox")).toBeNull()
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
        survivor_id: asiaID,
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
  fireEvent.change(screen.getByLabelText("Surviving Card"), {
    target: { value: asiaID },
  })
  fireEvent.click(screen.getByRole("button", { name: "Preview merge" }))
  await screen.findByText("Asia energy")
  const confirm = screen.getByRole("button", { name: "Confirm merge" })
  expect(confirm.hasAttribute("disabled")).toBe(true)
  expect(confirmed).toBe(false)
  const consent = screen.getByRole("checkbox", { name: /same printed design/ })
  fireEvent.blur(consent)
  await screen.findByText(
    "Check that both records show the same printed design."
  )
  expect(consent.getAttribute("aria-invalid")).toBe("true")
  fireEvent.submit(screen.getByRole("form", { name: "Confirm Card merge" }))
  await vi.waitFor(() => expect(document.activeElement).toBe(consent))
  expect(confirmed).toBe(false)
  fireEvent.click(consent)
  await vi.waitFor(() =>
    expect(consent.getAttribute("aria-invalid")).toBe("false")
  )
  fireEvent.click(confirm)
  await screen.findByText(/Merge saved/)
  expect(confirmed).toBe(true)
  expect(screen.getByText(/repair-1/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm merge" })).toBeNull()
})
