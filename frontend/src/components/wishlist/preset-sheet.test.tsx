import { afterEach, describe, expect, it, vi } from "vitest"
import { act, render, screen, cleanup } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { PresetSheet } from "./preset-sheet"
import type {
  ExpansionSetFacetOption,
  RarityFacetOption,
  StringFacetOption,
} from "@/generated/models"

const expansionSets: ExpansionSetFacetOption[] = [
  { id: "set-1", code: "S1", name: "Set 1", imageUrl: "", available: true },
  { id: "set-2", code: "S2", name: "Set 2", imageUrl: "", available: true },
]

const rarities: RarityFacetOption[] = [
  { id: "rarity-1", code: "C", name: "Common", available: true },
]

const categories: StringFacetOption[] = [
  { value: "Pokémon", available: true },
  { value: "Trainer", available: true },
]

const tags: StringFacetOption[] = [{ value: "Basic", available: true }]

function renderWithQuery(ui: React.ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  })
  return render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
}

describe("PresetSheet", () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it("validates untouched sets on preview and clears the error during correction", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ data: { count: 5, cards: [] } }), {
        status: 200,
        headers: { "content-type": "application/json" },
      })
    )
    vi.stubGlobal("fetch", fetchMock)
    renderWithQuery(
      <PresetSheet
        open
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )
    expect(screen.queryByRole("alert")).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Preview" }))
    expect((await screen.findByRole("alert")).textContent).toContain(
      "Select at least one Expansion Set."
    )
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole("button", { name: "Set 1" }))
    expect(screen.queryByRole("alert")).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Preview" }))
    expect(await screen.findByText("5 Cards will be added")).toBeTruthy()
  })

  it("keeps all choices, invalidates previews on quantity changes, and applies once", async () => {
    const writes: { path: string; data: unknown }[] = []
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input, init) => {
        writes.push({
          path: new URL(String(input)).pathname,
          data: JSON.parse(init.body),
        })
        return new Response(JSON.stringify({ data: { count: 5, cards: [] } }), {
          status: 200,
          headers: { "content-type": "application/json" },
        })
      })
    )
    const onOpenChange = vi.fn()
    const onAnnounce = vi.fn()
    renderWithQuery(
      <PresetSheet
        open
        onOpenChange={onOpenChange}
        onAnnounce={onAnnounce}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )
    for (const name of ["Set 1", "Common", "Pokémon", "Basic"])
      await userEvent.click(screen.getByRole("button", { name }))
    await userEvent.click(screen.getByRole("button", { name: "Preview" }))
    await screen.findByText("5 Cards will be added")
    const quantity = screen.getByRole("spinbutton", {
      name: "Quantity per Card",
    })
    await userEvent.clear(quantity)
    await userEvent.tab()
    expect(await screen.findByText(/Enter a whole quantity/)).toBeTruthy()
    expect(screen.queryByText("5 Cards will be added")).toBeNull()
    expect(
      screen.getByRole("button", { name: "Add to Wishlist" })
    ).toHaveProperty("disabled", true)
    await userEvent.type(quantity, "3")
    expect(screen.queryByText(/Enter a whole quantity/)).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Preview" }))
    await screen.findByText("5 Cards will be added")
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Wishlist" })
    )
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(onAnnounce).toHaveBeenCalledExactlyOnceWith(
      "Added 5 Cards to your Wishlist."
    )
    expect(writes).toEqual([
      {
        path: "/wishlist/preset/preview",
        data: {
          expansionSetIds: ["set-1"],
          rarityIds: ["rarity-1"],
          categories: ["Pokémon"],
          tags: ["Basic"],
          quantity: 1,
        },
      },
      {
        path: "/wishlist/preset/preview",
        data: {
          expansionSetIds: ["set-1"],
          rarityIds: ["rarity-1"],
          categories: ["Pokémon"],
          tags: ["Basic"],
          quantity: 3,
        },
      },
      {
        path: "/wishlist/preset/apply",
        data: {
          expansionSetIds: ["set-1"],
          rarityIds: ["rarity-1"],
          categories: ["Pokémon"],
          tags: ["Basic"],
          quantity: 3,
        },
      },
    ])
    expect(
      screen.getByRole("button", { name: "Set 1" }).getAttribute("aria-pressed")
    ).toBe("false")
  })

  it.each(["preview", "apply"])(
    "keeps choices after a failed %s and permits retry",
    async (action) => {
      let fail = true
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input) => {
          const rejected = String(input).endsWith(action) && fail
          if (rejected) fail = false
          return new Response(
            JSON.stringify(
              rejected
                ? { detail: "Try again." }
                : { data: { count: 2, cards: [] } }
            ),
            {
              status: rejected ? 500 : 200,
              headers: { "content-type": "application/json" },
            }
          )
        })
      )
      const onOpenChange = vi.fn()
      renderWithQuery(
        <PresetSheet
          open
          onOpenChange={onOpenChange}
          onAnnounce={vi.fn()}
          expansionSets={expansionSets}
          rarities={rarities}
          categories={categories}
          tags={tags}
        />
      )
      await userEvent.click(screen.getByRole("button", { name: "Set 1" }))
      await userEvent.click(screen.getByRole("button", { name: "Preview" }))
      if (action === "apply") {
        await screen.findByText("2 Cards will be added")
        await userEvent.click(
          screen.getByRole("button", { name: "Add to Wishlist" })
        )
      }
      expect((await screen.findByRole("alert")).textContent).toContain(
        "Try again."
      )
      expect(
        screen
          .getByRole("button", { name: "Set 1" })
          .getAttribute("aria-pressed")
      ).toBe("true")
      expect(onOpenChange).not.toHaveBeenCalled()
      await userEvent.click(
        screen.getByRole("button", {
          name: action === "apply" ? "Add to Wishlist" : "Preview",
        })
      )
      if (action === "preview") await screen.findByText("2 Cards will be added")
      else expect(onOpenChange).toHaveBeenCalledWith(false)
      expect(screen.queryByRole("alert")).toBeNull()
    }
  )

  it("ignores a preview response after its quantity changes", async () => {
    let resolve!: (response: Response) => void
    const fetchMock = vi.fn(
      () =>
        new Promise<Response>((done) => {
          resolve = done
        })
    )
    vi.stubGlobal("fetch", fetchMock)
    renderWithQuery(
      <PresetSheet
        open
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )
    await userEvent.click(screen.getByRole("button", { name: "Set 1" }))
    await userEvent.click(screen.getByRole("button", { name: "Preview" }))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await userEvent.click(
      screen.getByRole("button", { name: "Increase quantity" })
    )
    await act(async () =>
      resolve(
        new Response(JSON.stringify({ data: { count: 9, cards: [] } }), {
          status: 200,
          headers: { "content-type": "application/json" },
        })
      )
    )
    expect(screen.queryByText("9 Cards will be added")).toBeNull()
    expect(
      screen.getByRole("button", { name: "Add to Wishlist" })
    ).toHaveProperty("disabled", true)
  })

  it("renders with the correct heading", () => {
    renderWithQuery(
      <PresetSheet
        open={true}
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )

    expect(
      screen.getByRole("heading", { name: "Fill from sets" })
    ).toBeDefined()
  })

  it("shows expansion sets as wrapping chips", () => {
    renderWithQuery(
      <PresetSheet
        open={true}
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )

    expect(screen.getByRole("button", { name: "Set 1" })).toBeDefined()
    expect(screen.getByRole("button", { name: "Set 2" })).toBeDefined()
  })

  it("shows optional category filters", () => {
    renderWithQuery(
      <PresetSheet
        open={true}
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )

    expect(screen.getByRole("button", { name: "Pokémon" })).toBeDefined()
    expect(screen.getByRole("button", { name: "Trainer" })).toBeDefined()
  })

  it("has a quantity stepper that starts at 1", () => {
    renderWithQuery(
      <PresetSheet
        open={true}
        onOpenChange={vi.fn()}
        onAnnounce={vi.fn()}
        expansionSets={expansionSets}
        rarities={rarities}
        categories={categories}
        tags={tags}
      />
    )

    expect(screen.getByText("Quantity per Card")).toBeDefined()
    expect(
      screen.getByRole("spinbutton", { name: "Quantity per Card" })
    ).toHaveProperty("value", "1")
  })
})
