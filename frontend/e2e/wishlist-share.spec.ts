import AxeBuilder from "@axe-core/playwright"
import { test, expect } from "playwright/test"
import type { Page, Route } from "playwright/test"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

const SHARED_PAGE = "/s/profile-ash/wishlist"
const SHARED_API = "/shared/profile-ash/wishlist"
const card = {
  id: "card-pikachu",
  name: "Pikachu",
  localId: "025",
  category: "Pokémon",
  tags: ["Basic"],
  illustrator: "someone",
  imageUrl: "",
  expansionSet: {
    id: "00000000-0000-4000-8000-000000000001",
    code: "TST",
    name: "Test Set",
    imageUrl: "",
  },
  rarity: {
    id: "00000000-0000-4000-8000-000000000002",
    code: "C",
    name: "Common",
  },
}

interface StubBody {
  data?: unknown
  detail?: string
  meta?: { total: number; page: number; limit: number }
}

function reply(route: Route, body: StubBody, status = 200) {
  const headers = {
    "access-control-allow-origin": route.request().headers()["origin"] ?? "",
    "access-control-allow-credentials": "true",
    "access-control-allow-headers": "authorization, content-type",
    "access-control-allow-methods": "GET, POST, DELETE, OPTIONS",
  }
  if (route.request().method() === "OPTIONS" || status === 204)
    return route.fulfill({ status: 204, headers })
  return route.fulfill({
    status,
    headers,
    contentType: "application/json",
    body: JSON.stringify(body),
  })
}

async function stubWishlist(page: Page, viewerSlug = "profile-ash") {
  const state = { shared: true, owned: 2, wanted: 3 }
  const entries: string[] = []
  await page.route("http://api:8080/**", (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    if (route.request().method() === "OPTIONS") return reply(route, {})
    if (path === "/profile")
      return reply(route, { data: { slug: viewerSlug, name: "Ash Ketchum" } })
    if (path === "/wishlist/meta")
      return reply(route, { data: { shared: state.shared } })
    if (path === "/wishlist/share") {
      state.shared = route.request().method() === "POST"
      return reply(
        route,
        { data: { slug: "profile-ash" } },
        state.shared ? 200 : 204
      )
    }
    if (path === SHARED_API)
      return state.shared
        ? reply(route, { data: { ownerName: "Ash Ketchum" } })
        : reply(route, { detail: "not found" }, 404)
    if (path === "/wishlist" || path === `${SHARED_API}/entries`) {
      entries.push(url.href)
      const data =
        url.searchParams.get("name") === "Absent"
          ? []
          : [
              {
                card,
                ownedQuantity: state.owned,
                wantedQuantity: state.wanted,
                fulfilled: state.owned >= state.wanted,
                viewerOwnedQuantity: 8,
              },
            ]
      return reply(route, {
        data,
        meta: { total: data.length, page: 1, limit: 100 },
      })
    }
    if (path.endsWith("/facets"))
      return reply(route, {
        data: { expansionSets: [], rarities: [], categories: [], tags: [] },
      })
    if (path === "/catalog/series")
      return reply(route, { data: { series: [], ungroupedExpansionSets: [] } })
    return route.fallback()
  })
  return { state, entries }
}

// Client navigation lets the browser's API stubs answer the route loader.
async function openPath(page: Page, path: string) {
  await page.evaluate((next) => {
    window.history.pushState(null, "", next)
    window.dispatchEvent(new PopStateEvent("popstate", { state: null }))
  }, path)
}

test("a Guest can clear a filtered Shared Wishlist after unusable values are removed", async ({
  page,
}) => {
  const { entries } = await stubWishlist(page)
  await page.goto("/")
  await openPath(
    page,
    `${SHARED_PAGE}?name=Pika&status=needed&rarityId=bad&page=9`
  )
  await expect(
    page.getByText("Some filters were removed because they could not be used.")
  ).toBeVisible()
  await expect(page.getByRole("list").getByText("Owns 2 of 3")).toBeVisible()
  await expect(
    page.getByText("Sign in to see what you own of these Cards.")
  ).toBeVisible()
  await expect(page.getByText("You own 8")).toHaveCount(0)
  await expect(page.getByRole("list").getByRole("spinbutton")).toHaveCount(0)
  const first = new URL(entries[0])
  expect(first.searchParams.get("page")).toBe("1")
  expect(first.searchParams.has("rarityId")).toBe(false)
  await page.getByRole("button", { name: "Clear filters" }).click()
  await expect(page.getByLabel("Card name")).toHaveValue("")
  await expect(
    page.getByRole("button", { name: "All", exact: true })
  ).toHaveAttribute("aria-pressed", "true")
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([])
})

test.describe("Filtered Wishlist sharing", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()

  test("copies filters from the owner route, resets the choice, and revokes both links", async ({
    page,
  }) => {
    const { state } = await stubWishlist(page)
    // The stack uses HTTP. Fake only the clipboard edge, never authentication.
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
    const filters = new URLSearchParams({
      name: "Pika",
      localId: "025",
      status: "needed",
      tag: '["Basic","2"]',
      category: '["Pokémon","Trainer"]',
      expansionSetId: '["00000000-0000-4000-8000-000000000001"]',
      rarityId: '["00000000-0000-4000-8000-000000000002"]',
      page: "8",
      viewerFilter: "have",
    })
    await openPath(page, `/wishlist?${filters}`)
    const trigger = page.getByRole("button", { name: "Shared", exact: true })
    await trigger.click()
    const dialog = page.getByRole("dialog", { name: "Share", exact: true })
    await expect(
      dialog.getByRole("button", { name: "Current view" })
    ).toHaveAttribute("aria-pressed", "true")
    const current = await dialog
      .getByRole("textbox", { name: "Share link" })
      .inputValue()
    const currentUrl = new URL(current)
    expect(currentUrl.pathname).toBe(SHARED_PAGE)
    expect(currentUrl.searchParams.has("page")).toBe(false)
    expect(currentUrl.searchParams.has("viewerFilter")).toBe(false)
    expect(currentUrl.searchParams.get("name")).toBe("Pika")
    expect(currentUrl.searchParams.get("localId")).toBe("025")
    expect(currentUrl.searchParams.get("tag")).toBe('["Basic","2"]')
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      current
    )
    await dialog.getByRole("button", { name: "Whole list" }).click()
    const whole = `${currentUrl.origin}${SHARED_PAGE}`
    await expect(
      dialog.getByRole("textbox", { name: "Share link" })
    ).toHaveValue(whole)
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      whole
    )
    await page.keyboard.press("Escape")
    await expect(trigger).toBeFocused()
    await trigger.click()
    await expect(
      dialog.getByRole("button", { name: "Current view" })
    ).toHaveAttribute("aria-pressed", "true")
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([])
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByText("Copied", { exact: true })).toBeVisible()
    await page.keyboard.press("Escape")
    await page.getByLabel("Card name").fill("Eevee")
    await page.getByRole("button", { name: "Search", exact: true }).click()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      current
    )

    state.owned = 3
    state.wanted = 4
    await openPath(page, `${currentUrl.pathname}${currentUrl.search}`)
    await expect(page.getByRole("list").getByText("Owns 3 of 4")).toBeVisible()
    await openPath(page, "/wishlist")
    await trigger.click()
    await dialog
      .getByRole("switch", { name: "Anyone with the link can view" })
      .click()
    await dialog
      .getByRole("button", { name: "Stop sharing", exact: true })
      .click()
    await expect(
      dialog.getByRole("textbox", { name: "Share link" })
    ).toHaveCount(0)
    await page.keyboard.press("Escape")
    for (const link of [current, whole]) {
      await openPath(page, "/")
      const url = new URL(link)
      await openPath(page, `${url.pathname}${url.search}`)
      await expect(
        page.getByRole("heading", { name: "Wishlist not found", level: 1 })
      ).toBeVisible()
    }
  })

  test("keeps the recipient's holdings separate from owner-relative status", async ({
    page,
  }) => {
    const { entries } = await stubWishlist(page, "profile-friend")
    await signInAsTestUser(page)
    await openPath(page, `${SHARED_PAGE}?name=Pika&status=needed`)
    await expect(
      page.getByRole("banner").getByRole("button", { name: "User menu" })
    ).toBeVisible()
    const list = page.getByRole("list")
    await expect(list.getByText("Owns 2 of 3")).toBeVisible()
    await expect(list.getByText("Still needed", { exact: true })).toBeVisible()
    await expect(list.getByText("You own 8")).toBeVisible()
    await page.getByRole("button", { name: "I have it", exact: true }).click()
    await expect
      .poll(() =>
        entries.some((entry) => {
          const params = new URL(entry).searchParams
          return (
            params.get("viewerFilter") === "have" &&
            params.get("status") === "needed"
          )
        })
      )
      .toBe(true)
  })
})
