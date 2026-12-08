import AxeBuilder from "@axe-core/playwright"
import { test, expect } from "playwright/test"
import type { Page, Route } from "playwright/test"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

// A Guest opens a Shared Collection's link (ADR-0025): no sign-in, read-only,
// the owner's name shown, and `noindex`. The API answers from stubs, so the
// spec needs no seeded backend. A direct load runs the route loader on the dev
// server, where browser-level stubs don't apply, so the page is reached by
// client navigation from `/`, as the catalog guest specs do.
const PROFILE = "profile-ash"
const COLLECTION = "holiday-binder-3f9a2"
const API = `**/shared/${PROFILE}/${COLLECTION}`

const expansionSet = {
  id: "set-1",
  code: "TST",
  name: "Test Set",
  imageUrl: "",
}
const pikachu = {
  id: "card-pikachu",
  name: "Pikachu",
  localId: "025",
  category: "Pokémon",
  tags: [],
  illustrator: "someone",
  imageUrl: "",
  expansionSet,
  rarity: { id: "rarity-1", code: "C", name: "Common" },
}

// The JSON bodies the API answers with: an envelope, or an error detail.
interface ApiBody {
  data?: unknown
  meta?: { total: number; page: number; limit: number }
  detail?: string
}

function reply(route: Route, status: number, body: ApiBody) {
  return route.fulfill({
    status,
    contentType: "application/json",
    headers: {
      // Echo the caller's origin instead of hard-coding the port.
      "access-control-allow-origin": route.request().headers()["origin"] ?? "",
      "access-control-allow-credentials": "true",
      "access-control-allow-headers": "authorization, content-type",
      "access-control-allow-methods": "GET, OPTIONS",
    },
    body: JSON.stringify(body),
  })
}

async function stubSharedCollection(page: Page) {
  await page.route(API, (route) =>
    reply(route, 200, {
      data: {
        ownerName: "Ash Ketchum",
        title: "Holiday Binder",
        description: "Cards for the trade table",
      },
    })
  )
  await page.route(`${API}/entries*`, (route) =>
    reply(route, 200, {
      data: [{ card: pikachu, quantity: 2 }],
      meta: { total: 1, page: 1, limit: 100 },
    })
  )
  await page.route(`${API}/facets*`, (route) =>
    reply(route, 200, {
      data: { categories: [], expansionSets: [], rarities: [], tags: [] },
    })
  )
  await page.route("**/catalog/series", (route) =>
    reply(route, 200, { data: { series: [], ungroupedExpansionSets: [] } })
  )
}

for (const signedIn of [false, true]) {
  test.describe(
    `Filtered shared binder as ${signedIn ? "a signed-in viewer" : "a Guest"}`,
    signedIn ? { tag: SIGNED_IN_TAG } : {},
    () => {
      if (signedIn) useSignedInSuite()

      test("opens cards first, keeps full Pages separate, and clears to current results", async ({
        page,
      }) => {
        await stubSharedCollection(page)
        const layout = { rows: 1, columns: 2, leafCount: 1, capacity: 4 }
        await page.route(API, (route) =>
          reply(route, 200, {
            data: {
              ownerName: "Ash Ketchum",
              title: "Holiday Binder",
              description: "Cards for the trade table",
              binder: { layout, unidentifiedCount: 1 },
            },
          })
        )
        const entries: URL[] = []
        await page.route(`${API}/entries*`, (route) => {
          const url = new URL(route.request().url())
          if (route.request().method() === "GET") entries.push(url)
          const empty = url.searchParams.has("name")
          return reply(route, 200, {
            data: empty ? [] : [{ card: pikachu, quantity: 7 }],
            meta: { total: empty ? 0 : 1, page: 1, limit: 100 },
          })
        })
        const pages: string[] = []
        await page.route(`${API}/pages/*`, (route) => {
          const path = new URL(route.request().url()).pathname
          if (route.request().method() === "GET") pages.push(path)
          const pageNumber = Number(path.split("/").at(-1))
          return reply(route, 200, {
            data: {
              page: pageNumber,
              leaf: 1,
              side: pageNumber === 1 ? "front" : "back",
              layout,
              cardTotal: 2,
              unidentifiedCount: pageNumber === 1 ? 1 : 0,
              slots:
                pageNumber === 1
                  ? [
                      { row: 1, column: 1, state: "card", card: pikachu },
                      { row: 1, column: 2, state: "unidentified", card: null },
                    ]
                  : [
                      { row: 1, column: 1, state: "empty", card: null },
                      { row: 1, column: 2, state: "empty", card: null },
                    ],
            },
          })
        })
        if (signedIn) await signInAsTestUser(page)
        await page.goto("/")
        const query = new URLSearchParams({
          name: "Missing",
          localId: "025",
          expansionSetId:
            '["00000000-0000-4000-8000-000000000001","00000000-0000-4000-8000-000000000002"]',
          rarityId:
            '["00000000-0000-4000-8000-000000000003","00000000-0000-4000-8000-000000000004"]',
          category: '["Pokémon","Trainer"]',
          tag: '["Basic","2"]',
          page: "8",
          binderPage: "2",
        })
        await page.evaluate((path) => {
          window.history.pushState(null, "", path)
          window.dispatchEvent(new PopStateEvent("popstate", { state: null }))
        }, `/s/${PROFILE}/${COLLECTION}?${query}`)
        await expect(
          page.getByText("No Cards in this Collection match these filters.")
        ).toBeVisible()
        await expect(page.getByLabel("Card name")).toHaveValue("Missing")
        await expect(page.getByLabel("Card number")).toHaveValue("025")
        await expect(
          page.getByRole("button", { name: "Remove Basic", exact: true })
        ).toBeVisible()
        await expect(
          page.getByRole("region", { name: "Binder page" })
        ).toBeHidden()
        expect(entries.length).toBeGreaterThan(0)
        const params = entries[0].searchParams
        expect(params.get("name")).toBe("Missing")
        expect(params.get("localId")).toBe("025")
        expect(params.getAll("expansionSetId")).toEqual([
          "00000000-0000-4000-8000-000000000001",
          "00000000-0000-4000-8000-000000000002",
        ])
        expect(params.getAll("rarityId")).toEqual([
          "00000000-0000-4000-8000-000000000003",
          "00000000-0000-4000-8000-000000000004",
        ])
        expect(params.getAll("category")).toEqual(["Pokémon", "Trainer"])
        expect(params.getAll("tag")).toEqual(["Basic", "2"])
        expect(
          new Set(entries.map((url) => url.searchParams.get("page")))
        ).toEqual(new Set(["1"]))
        expect(params.has("binderPage")).toBe(false)

        await page.getByText("View full binder Pages", { exact: true }).click()
        const binder = page.getByRole("region", { name: "Binder page" })
        await expect(
          binder.getByRole("group", {
            name: "Row 1, column 1: Pikachu, Test Set",
          })
        ).toBeVisible()
        await expect(binder.getByText("Unidentified")).toBeVisible()
        await expect(binder.getByRole("button")).toHaveCount(0)
        await expect(page.getByText("Page 1 of 2")).toBeVisible()
        await page.getByRole("button", { name: "Next page" }).click()
        await expect(page.getByText("Leaf 1, back")).toBeVisible()
        expect(new Set(pages)).toEqual(
          new Set([
            `/shared/${PROFILE}/${COLLECTION}/pages/1`,
            `/shared/${PROFILE}/${COLLECTION}/pages/2`,
          ])
        )
        await expect(page.getByLabel("Card name")).toHaveValue("Missing")

        await page.getByRole("button", { name: "Clear filters" }).click()
        await expect(
          page.getByRole("list").getByText("Quantity: 7")
        ).toBeVisible()
        await expect(
          page.getByRole("list").getByRole("spinbutton")
        ).toHaveCount(0)
        await expect(page.getByLabel("Card name")).toHaveValue("")
        await expect(page.getByLabel("Card number")).toHaveValue("")
        await expect(
          page.getByText("View full binder Pages", { exact: true })
        ).toHaveCount(0)
        const whole = entries.at(-1)!.searchParams
        expect(Object.fromEntries(whole)).toEqual({ limit: "100", page: "1" })
      })
    }
  )
}

test.describe("Shared Collection as a Guest", () => {
  test("opens the link read-only, names the owner, and asks search engines to skip it", async ({
    page,
  }) => {
    await stubSharedCollection(page)
    await page.goto("/")
    await page.evaluate((path) => {
      window.history.pushState(null, "", path)
      window.dispatchEvent(new PopStateEvent("popstate", { state: null }))
    }, `/s/${PROFILE}/${COLLECTION}`)

    await expect(
      page.getByRole("heading", { name: "Holiday Binder", level: 1 })
    ).toBeVisible()
    await expect(page.getByText("Shared by Ash Ketchum")).toBeVisible()
    await expect(page.getByText("Cards for the trade table")).toBeVisible()
    await expect(page.getByRole("link", { name: "Pikachu" })).toBeVisible()
    // The quantity is read-only: no stepper, input or button in the card list.
    const list = page.getByRole("list")
    await expect(list.getByText("Quantity: 2")).toBeVisible()
    await expect(list.getByRole("button")).toHaveCount(0)
    await expect(list.getByRole("spinbutton")).toHaveCount(0)
    await expect(list.getByRole("textbox")).toHaveCount(0)
    await expect(page.locator('meta[name="robots"]')).toHaveAttribute(
      "content",
      "noindex"
    )

    const results = await new AxeBuilder({ page }).analyze()
    expect(results.violations).toEqual([])
  })
})
