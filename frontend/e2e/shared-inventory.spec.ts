import { test, expect } from "playwright/test"
import type { Page, Route } from "playwright/test"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

const PROFILE = "ash-ketchum-profile"
const PATH = `/s/${PROFILE}/inventory/first-link`
const FACETS = {
  data: { categories: [], expansionSets: [], rarities: [], tags: [] },
}

const entry = (index: number, quantity = 9) => ({
  card: {
    id: `inventory-card-${index}`,
    name: `Inventory Card ${index}`,
    localId: String(index),
    category: "Pokémon",
    tags: [],
    illustrator: "",
    imageUrl: "",
    expansionSet: { id: "set-1", code: "TST", name: "Test Set", imageUrl: "" },
    rarity: { id: "rarity-1", code: "C", name: "Common" },
  },
  quantity,
})

function reply(route: Route, status: number, body: unknown) {
  return route.fulfill({
    status,
    contentType: "application/json",
    headers: {
      "access-control-allow-origin": route.request().headers()["origin"] ?? "",
      "access-control-allow-headers": "authorization, content-type",
      "access-control-allow-methods": "GET, POST, DELETE, OPTIONS",
      "cache-control": "private, no-store",
    },
    body: status === 204 ? undefined : JSON.stringify(body),
  })
}

async function visit(page: Page, path: string) {
  await page.evaluate((next) => {
    window.history.pushState(null, "", next)
    window.dispatchEvent(new PopStateEvent("popstate", { state: null }))
  }, path)
}

// Browser stubs own rendering and lifecycle proof. The real API suite owns
// aggregation, publication, credentials and owner-only authorization.
async function stubInventory(page: Page) {
  let slug = ""
  let generation = 0
  let rows = [entry(1)]
  const pages = new Set<number>()
  await page.route("**/inventory/share", (route) => {
    const method = route.request().method()
    if (method === "OPTIONS") return reply(route, 204, {})
    if (method === "POST" && !slug)
      slug = ++generation === 1 ? "first-link" : "second-link"
    if (method === "DELETE") slug = ""
    return reply(route, method === "DELETE" ? 204 : 200, {
      data: { profileSlug: PROFILE, slug },
    })
  })
  const readShared = (route: Route) => {
    if (route.request().method() === "OPTIONS") return reply(route, 204, {})
    const url = new URL(route.request().url())
    const segments = url.pathname.split("/")
    if (!slug || segments[4] !== slug)
      return reply(route, 404, { detail: "shared inventory not found" })
    if (segments[5] === "entries") {
      const number = Number(url.searchParams.get("page") ?? 1)
      const limit = Number(url.searchParams.get("limit") ?? 100)
      pages.add(number)
      return reply(route, 200, {
        data: rows.slice((number - 1) * limit, number * limit),
        meta: { total: rows.length, page: number, limit },
      })
    }
    return reply(route, 200, { data: { ownerName: "Ash Ketchum" } })
  }
  await page.route(`**/shared/${PROFILE}/inventory/**`, readShared)
  await page.route("**/inventory/cards?*", (route) =>
    reply(route, 200, {
      data: rows,
      meta: { total: rows.length, page: 1, limit: 100 },
    })
  )
  await page.route("**/inventory/cards/facets*", (route) =>
    reply(route, 200, FACETS)
  )
  await page.route("**/catalog/series", (route) =>
    reply(route, 200, {
      data: { series: [], ungroupedExpansionSets: [] },
    })
  )
  return {
    enable: () => {
      slug = "first-link"
    },
    setRows: (next: ReturnType<typeof entry>[]) => {
      rows = next
    },
    pages,
    attachSharedRead: (guest: Page) =>
      guest.route(`**/shared/${PROFILE}/inventory/**`, readShared),
  }
}

test("Guest sees read-only totals on every page, fresh quantities and empty holdings", async ({
  page,
}) => {
  const inventory = await stubInventory(page)
  inventory.enable()
  inventory.setRows(Array.from({ length: 101 }, (_, i) => entry(i)))
  await page.goto("/")
  await visit(page, PATH)
  await expect(
    page.getByRole("heading", { name: "Master Inventory", exact: true })
  ).toBeVisible()
  await expect(page.getByText("Shared by Ash Ketchum")).toBeVisible()
  await expect(page.getByText("Quantity: 9").first()).toBeVisible()
  await expect(page.getByRole("switch")).toHaveCount(0)
  await expect(
    page.getByRole("button", { name: /Increase quantity|Add card|Share/ })
  ).toHaveCount(0)
  await expect(page.locator('meta[name="robots"]')).toHaveAttribute(
    "content",
    "noindex"
  )
  await expect
    .poll(async () => {
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
      return inventory.pages.has(2)
    })
    .toBe(true)
  await expect(page.getByText("101 of 101 cards loaded")).toBeVisible()

  await visit(page, "/")
  inventory.setRows([entry(1, 10)])
  await visit(page, PATH)
  await expect(page.getByText("Quantity: 10")).toBeVisible()
  await visit(page, "/")
  inventory.setRows([])
  await visit(page, PATH)
  await expect(
    page.getByText("This Master Inventory has no Cards yet.")
  ).toBeVisible()
})

test.describe("Master Inventory sharing", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()

  test("owner sees the privacy notice, copies a link, revokes it and gets a fresh identity", async ({
    page,
    browser,
  }) => {
    const inventory = await stubInventory(page)
    const guestContext = await browser.newContext()
    const guest = await guestContext.newPage()
    await inventory.attachSharedRead(guest)
    try {
      await signInAsTestUser(page)
      await page.goto("/")
      await visit(page, "/inventory")
      await page.getByRole("button", { name: "Share", exact: true }).click()
      const toggle = page.getByRole("switch", {
        name: "Anyone with the link can view",
      })
      await expect(toggle).not.toBeChecked()
      await expect(
        page.getByText(
          "Totals include private Collections and Trade Inbox. Collection names and locations stay hidden."
        )
      ).toBeVisible()
      await toggle.click()
      await expect(toggle).toBeChecked()
      const link = page.getByRole("textbox", { name: "Share link" })
      await expect(link).toHaveValue(new URL(PATH, page.url()).href)
      await page.getByRole("button", { name: "Copy", exact: true }).click()
      // The compose HTTP host has no Clipboard API; manual copying remains available.
      await expect(
        page.getByRole("status").filter({ hasText: /Copied|Could not copy/ })
      ).toBeVisible()
      await guest.goto("/")
      await visit(guest, PATH)
      await expect(guest.getByText("Shared by Ash Ketchum")).toBeVisible()
      await expect(guest.getByText("Quantity: 9")).toBeVisible()
      await toggle.click()
      await page
        .getByRole("button", { name: "Stop sharing", exact: true })
        .click()
      await expect(toggle).not.toBeChecked()
      await visit(guest, "/")
      await visit(guest, PATH)
      await expect(
        guest.getByRole("heading", { name: /not found/i })
      ).toBeVisible()
      await page.keyboard.press("Escape")
      await visit(page, PATH)
      await expect(
        page.getByRole("heading", { name: /not found/i })
      ).toBeVisible()

      await visit(page, "/inventory")
      await page.getByRole("button", { name: "Share", exact: true }).click()
      await page.getByRole("switch").click()
      await expect(
        page.getByRole("textbox", { name: "Share link" })
      ).toHaveValue(
        new URL(`/s/${PROFILE}/inventory/second-link`, page.url()).href
      )
      await page.keyboard.press("Escape")
      await visit(page, PATH)
      await expect(
        page.getByRole("heading", { name: /not found/i })
      ).toBeVisible()
      await visit(page, `/s/${PROFILE}/inventory/second-link`)
      await expect(page.getByText("Shared by Ash Ketchum")).toBeVisible()
      await expect(page.getByText("Quantity: 9")).toBeVisible()
      await visit(guest, "/")
      await visit(guest, PATH)
      await expect(
        guest.getByRole("heading", { name: /not found/i })
      ).toBeVisible()
      await visit(guest, `/s/${PROFILE}/inventory/second-link`)
      await expect(guest.getByText("Quantity: 9")).toBeVisible()
    } finally {
      await guestContext.close()
    }
  })
})
