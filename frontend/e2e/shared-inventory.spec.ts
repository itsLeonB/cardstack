import { test, expect } from "playwright/test"
import type { Page, Route } from "playwright/test"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

const PROFILE = "ash-ketchum-profile"
const PATH = `/s/${PROFILE}/inventory/first-link`
const SET = "00000000-0000-4000-8000-000000000001"
const RARITY = "00000000-0000-4000-8000-000000000002"
const OTHER_SET = "00000000-0000-4000-8000-000000000003"
const OTHER_RARITY = "00000000-0000-4000-8000-000000000004"
const FACETS = {
  data: {
    categories: [
      { value: "Pokémon", available: true },
      { value: "Trainer", available: true },
    ],
    expansionSets: [
      { id: SET, code: "TST", name: "Test Set", available: true },
      { id: OTHER_SET, code: "ALT", name: "Other Set", available: true },
    ],
    rarities: [
      { id: RARITY, code: "C", name: "Common", available: true },
      { id: OTHER_RARITY, code: "R", name: "Rare", available: true },
    ],
    tags: [
      { value: "Basic", available: true },
      { value: "2", available: true },
    ],
  },
}

const entry = (index: number, quantity = 9) => ({
  card: {
    id: `inventory-card-${index}`,
    name: `Inventory Card ${index}`,
    localId: String(index),
    category: "Pokémon",
    tags: ["Basic"],
    illustrator: "",
    imageUrl: "",
    expansionSet: { id: SET, code: "TST", name: "Test Set", imageUrl: "" },
    rarity: { id: RARITY, code: "C", name: "Common" },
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
  const requests: URL[] = []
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
      requests.push(url)
      const filtered = rows.filter(({ card }) => {
        const params = url.searchParams
        const name = params.get("name")
        return (
          (name === null ||
            card.name.toLowerCase().includes(name.toLowerCase())) &&
          (!params.has("localId") || card.localId === params.get("localId")) &&
          ["expansionSetId", "rarityId", "category", "tag"].every((key) => {
            const values = params.getAll(key)
            if (!values.length) return true
            if (key === "expansionSetId")
              return values.includes(card.expansionSet.id)
            if (key === "rarityId") return values.includes(card.rarity.id)
            if (key === "category") return values.includes(card.category)
            return values.some((value) => card.tags.includes(value))
          })
        )
      })
      return reply(route, 200, {
        data: filtered.slice((number - 1) * limit, number * limit),
        meta: { total: filtered.length, page: number, limit },
      })
    }
    if (segments[5] === "facets") return reply(route, 200, FACETS)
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
    requests,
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

test("Guest can change and clear saved combinations, including unusable and empty filters", async ({
  page,
}) => {
  const inventory = await stubInventory(page)
  inventory.enable()
  inventory.setRows(Array.from({ length: 101 }, (_, i) => entry(i)))
  await page.goto("/")
  const filters = new URLSearchParams({
    name: "Inventory",
    localId: "1",
    page: "9",
    expansionSetId: JSON.stringify([SET, OTHER_SET, "bad"]),
    rarityId: JSON.stringify([RARITY, OTHER_RARITY]),
    category: '["Pokémon","Trainer"]',
    tag: '["Basic","2"]',
  })
  await visit(page, `${PATH}?${filters}`)
  await expect(
    page.getByText("Some filters were removed because they could not be used.")
  ).toBeVisible()
  await expect(page.getByLabel("Card name")).toHaveValue("Inventory")
  await expect(page.getByLabel("Card number")).toHaveValue("1")
  const chips = page.getByRole("group", { name: "Active filters" })
  for (const label of [
    "Test Set (TST)",
    "Other Set (ALT)",
    "Common",
    "Rare",
    "Pokémon",
    "Trainer",
    "Basic",
    "2",
  ])
    await expect(
      chips.getByRole("button", { name: `Remove ${label}`, exact: true })
    ).toBeVisible()
  await expect(page.getByText("1 of 1 cards loaded")).toBeVisible()
  const request = inventory.requests[0]
  expect(request.searchParams.get("page")).toBe("1")
  expect(request.searchParams.getAll("expansionSetId")).toEqual([
    SET,
    OTHER_SET,
  ])
  expect(request.searchParams.getAll("rarityId")).toEqual([
    RARITY,
    OTHER_RARITY,
  ])
  expect(request.searchParams.getAll("category")).toEqual([
    "Pokémon",
    "Trainer",
  ])
  expect(request.searchParams.getAll("tag")).toEqual(["Basic", "2"])
  await page.getByLabel("Card name").fill("Absent")
  await page.getByRole("button", { name: "Search", exact: true }).click()
  await expect(
    page.getByText("No Cards in this Master Inventory match these filters.")
  ).toBeVisible()
  await expect(
    chips.getByRole("button", { name: "Remove Basic", exact: true })
  ).toBeVisible()
  await chips.getByRole("button", { name: "Remove Basic", exact: true }).click()
  await expect(
    chips.getByRole("button", { name: "Remove Basic", exact: true })
  ).toHaveCount(0)
  await page.getByRole("button", { name: "Clear filters" }).click()
  await expect(page.getByLabel("Card name")).toHaveValue("")
  await expect(page.getByLabel("Card number")).toHaveValue("")
  await expect
    .poll(async () => {
      await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
      return inventory.pages.has(2)
    })
    .toBe(true)
  await expect(page.getByText("101 of 101 cards loaded")).toBeVisible()
  await page.getByLabel("Card name").fill("Inventory Card 100")
  await page.getByRole("button", { name: "Search", exact: true }).click()
  await expect(page.getByText("1 of 1 cards loaded")).toBeVisible()
  expect(inventory.requests.at(-1)?.searchParams.get("page")).toBe("1")
  await visit(page, "/")
  await visit(
    page,
    `${PATH}?name=${"x".repeat(65)}&rarityId=bad&tag=${encodeURIComponent('[{},""]')}`
  )
  await expect(
    page.getByText("Some filters were removed because they could not be used.")
  ).toBeVisible()
  await expect(page.getByLabel("Card name")).toHaveValue("")
  await expect(chips).toHaveCount(0)
  await expect(page.getByText(/10[01] of 101 cards loaded/)).toBeVisible()
  await visit(page, "/")
  await visit(page, `${PATH}?category=Absent`)
  await expect(
    page.getByText("No Cards in this Master Inventory match these filters.")
  ).toBeVisible()
  await expect(
    chips.getByRole("button", { name: "Remove Absent", exact: true })
  ).toBeVisible()
  await expect(
    page.getByText("Some filters were removed because they could not be used.")
  ).toHaveCount(0)
  await page.getByRole("button", { name: "Clear filters" }).click()
  await expect(page.getByText(/10[01] of 101 cards loaded/)).toBeVisible()
})

test.describe("Master Inventory sharing", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()

  test("copies the saved starting view or whole list and resets the choice on open", async ({
    page,
  }) => {
    const inventory = await stubInventory(page)
    inventory.enable()
    await page.addInitScript(() => {
      let copied = ""
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: {
          writeText: async (value: string) => {
            copied = value
          },
          readText: async () => copied,
        },
      })
    })
    await signInAsTestUser(page)
    await page.goto("/")
    const filters = new URLSearchParams({
      name: "Inventory",
      localId: "1",
      page: "8",
      viewerFilter: "have",
      expansionSetId: JSON.stringify([SET, OTHER_SET]),
      rarityId: JSON.stringify([RARITY, OTHER_RARITY]),
      category: '["Pokémon","Trainer"]',
      tag: '["Basic","2"]',
    })
    await visit(page, `/inventory?${filters}`)
    const trigger = page.getByRole("button", { name: "Shared", exact: true })
    await trigger.click()
    const dialog = page.getByRole("dialog", { name: "Share", exact: true })
    const field = dialog.getByRole("textbox", { name: "Share link" })
    await expect(
      dialog.getByRole("button", { name: "Current view" })
    ).toHaveAttribute("aria-pressed", "true")
    const current = await field.inputValue()
    const url = new URL(current)
    expect(url.pathname).toBe(PATH)
    expect([...url.searchParams.keys()].sort()).toEqual([
      "category",
      "expansionSetId",
      "localId",
      "name",
      "rarityId",
      "tag",
    ])
    for (const key of [
      "category",
      "expansionSetId",
      "localId",
      "name",
      "rarityId",
      "tag",
    ])
      expect(url.searchParams.get(key)).toBe(filters.get(key))
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      current
    )
    await dialog.getByRole("button", { name: "Whole list" }).click()
    await expect(field).toHaveValue(`${url.origin}${PATH}`)
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      `${url.origin}${PATH}`
    )
    await page.keyboard.press("Escape")
    await trigger.click()
    await expect(
      dialog.getByRole("button", { name: "Current view" })
    ).toHaveAttribute("aria-pressed", "true")
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    await page.keyboard.press("Escape")
    await page.getByLabel("Card name").fill("Absent")
    await page.getByRole("button", { name: "Search", exact: true }).click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      current
    )
    await visit(page, `${url.pathname}${url.search}`)
    await expect(page.getByText("1 of 1 cards loaded")).toBeVisible()
    await expect(page.getByLabel("Card name")).toHaveValue("Inventory")
    await expect(
      page.getByRole("button", { name: "Remove Basic", exact: true })
    ).toBeVisible()
    await expect(page.getByRole("spinbutton")).toHaveCount(0)
    await expect(
      page.getByRole("button", { name: "Shared", exact: true })
    ).toHaveCount(0)
    await page
      .getByRole("button", { name: "Remove Trainer", exact: true })
      .click()
    await expect(
      page.getByRole("button", { name: "Remove Trainer", exact: true })
    ).toHaveCount(0)
    await page.getByRole("button", { name: "Clear filters" }).click()
    await expect(page.getByLabel("Card name")).toHaveValue("")
    await visit(page, "/inventory")
    await trigger.click()
    await expect(dialog.getByRole("group", { name: "Link scope" })).toHaveCount(
      0
    )
    await expect(field).toHaveValue(`${url.origin}${PATH}`)
    await dialog
      .getByRole("switch", { name: "Anyone with the link can view" })
      .click()
    await dialog
      .getByRole("button", { name: "Stop sharing", exact: true })
      .click()
    await expect(field).toHaveCount(0)
    await page.keyboard.press("Escape")
    for (const suffix of [url.search, ""]) {
      await visit(page, "/")
      await visit(page, `${PATH}${suffix}`)
      await expect(
        page.getByRole("heading", { name: /not found/i })
      ).toBeVisible()
    }
  })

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
