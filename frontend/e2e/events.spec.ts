import { randomUUID } from "node:crypto"
import { expect, test } from "playwright/test"
import type { Locator, Page } from "playwright/test"
import { z } from "zod"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

async function eventApi(
  page: Page,
  path: string,
  method = "GET",
  body?: { nameOverride: string; keyPokemonCardIds: string[] }
) {
  return page.evaluate(
    async ({ apiPath, apiMethod, apiBody }) => {
      const token = await window.Clerk.session?.getToken()
      if (!token) throw new Error("Signed-in session is not ready")
      const response = await fetch("http://api:8080" + apiPath, {
        method: apiMethod,
        headers: {
          Authorization: "Bearer " + token,
          "Content-Type": "application/json",
        },
        body: apiBody === undefined ? undefined : JSON.stringify(apiBody),
      })
      return { status: response.status, body: await response.json() }
    },
    { apiPath: path, apiMethod: method, apiBody: body }
  )
}

async function chooseEventDeck(page: Page, deckName: string, index = 0) {
  await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
  const options = page.getByRole("option", {
    name: new RegExp("^" + deckName + " · Build [12]$"),
  })
  await expect(options).toHaveCount(2)
  const labels = await options.allTextContents()
  expect(new Set(labels).size).toBe(2)
  await options.nth(index).click()
}

function eventGroup(page: Page, name: string) {
  return page
    .getByRole("region", { name: "Events", exact: true })
    .locator("details")
    .filter({ has: page.locator("summary").getByText(name, { exact: true }) })
}

async function expectResultAccent(
  badges: Locator,
  accent: "green" | "red" | "neutral"
) {
  await expect(badges).toHaveCount(2)
  const colors = await badges.evaluateAll((elements) =>
    elements.map((element) => {
      const context = document.createElement("canvas").getContext("2d")!
      context.fillStyle = getComputedStyle(element).color
      context.fillRect(0, 0, 1, 1)
      return Array.from(context.getImageData(0, 0, 1, 1).data).slice(0, 3)
    })
  )
  for (const [red, green, blue] of colors) {
    if (accent === "green") {
      expect(green).toBeGreaterThan(red)
      expect(green).toBeGreaterThan(blue)
    } else if (accent === "red") {
      expect(red).toBeGreaterThan(green)
      expect(red).toBeGreaterThan(blue)
    } else
      expect(
        Math.max(red, green, blue) - Math.min(red, green, blue)
      ).toBeLessThan(40)
  }
}

test.describe("Private Events", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()
  test.use({ timezoneId: "America/Los_Angeles" })

  test("defaults a new Event to the player's local date", async ({ page }) => {
    await signInAsTestUser(page)
    await page.goto("/matches")
    await page.clock.setFixedTime(new Date("2026-12-30T01:30:00Z"))
    await page
      .getByRole("button", { name: "New Event", exact: true })
      .or(page.getByRole("link", { name: "New Event", exact: true }))
      .click()
    await expect(page.getByLabel("Event date", { exact: true })).toHaveValue(
      "2026-12-29"
    )
    await page.clock.setFixedTime(new Date())
    await expect(
      page.getByLabel("Event name", { exact: true })
    ).toHaveAttribute("required", "")
    await expect(
      page.getByLabel("Event date", { exact: true })
    ).toHaveAttribute("required", "")
    await expect(page.getByRole("button", { name: /Finish/ })).toHaveCount(0)
  })

  test("records and resumes BO1 Rounds within same-day Events", async ({
    page,
  }) => {
    test.setTimeout(120_000)
    await signInAsTestUser(page)
    const cardsResponse = await eventApi(
      page,
      "/catalog/cards?search=E2E%20Dragapult%20ex&limit=24"
    )
    expect(cardsResponse.status).toBe(200)
    const cards = z
      .object({ data: z.array(z.object({ id: z.string(), name: z.string() })) })
      .parse(cardsResponse.body).data
    const card = cards.find((item) => item.name === "E2E Dragapult ex")
    expect(card).toBeDefined()
    const deckName = "Event Deck " + randomUUID()
    for (let index = 0; index < 2; index++) {
      const response = await eventApi(page, "/decks", "POST", {
        nameOverride: deckName,
        keyPokemonCardIds: [card!.id],
      })
      expect(response.status).toBe(201)
    }
    const name = "Casual " + randomUUID()
    await page.goto("/matches")
    await page.getByRole("link", { name: "New Event", exact: true }).click()
    await page.getByRole("button", { name: "Save Event", exact: true }).click()
    await expect(page.getByLabel("Event name", { exact: true })).toBeFocused()
    await page.getByLabel("Event name", { exact: true }).fill(name)
    await page.getByLabel("Event date", { exact: true }).fill("2099-01-02")
    await chooseEventDeck(page, deckName)

    let interrupted = false
    await page.route("**/events", async (route) => {
      if (route.request().method() === "POST" && !interrupted) {
        interrupted = true
        const response = await route.fetch()
        expect(response.status()).toBe(201)
        await route.abort("failed")
      } else await route.continue()
    })
    await page.getByRole("button", { name: "Save Event", exact: true }).click()
    await expect(page.getByRole("alert")).toContainText(
      "Save was not confirmed"
    )
    await expect(page.getByLabel("Event name", { exact: true })).toBeDisabled()
    await page.reload()
    await expect(page.getByLabel("Event name", { exact: true })).toHaveValue(
      name
    )
    await expect(page.getByLabel("Event name", { exact: true })).toBeDisabled()
    await page.getByRole("button", { name: "Retry save", exact: true }).click()
    await page.unroute("**/events")
    const group = eventGroup(page, name)
    await expect(group).toHaveCount(1)
    await expect(group).toHaveAttribute("open", "")
    await expect(group).toContainText("No Rounds yet")
    await expect(
      page.locator("[data-sonner-toast]").filter({ hasText: "Saved." })
    ).toBeVisible()

    await group.getByRole("button", { name: "Add Round", exact: true }).click()
    await page
      .getByLabel("Notes (optional)")
      .fill("Started with an unknown opponent Deck.")
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await expect(
      group.getByRole("button", { name: "Round 1 · Unknown", exact: true })
    ).toBeVisible()
    await group.getByRole("button", { name: "Add Round", exact: true }).click()
    await page.getByLabel("Notes (optional)").fill("Another started game.")
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await expect(group.locator("li")).toHaveCount(2)
    await expect(group.getByText("In Progress", { exact: true })).toHaveCount(4)
    await expectResultAccent(
      group.locator("li").first().getByText("In Progress", { exact: true }),
      "neutral"
    )

    await group
      .getByRole("button", { name: "Round 1 · Unknown", exact: true })
      .click()
    await page.reload()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Started with an unknown opponent Deck."
    )
    await expect(
      page.getByRole("region", { name: "Event editor" })
    ).toContainText("Event date: 2099-01-02")
    await expect(
      page.getByRole("combobox", { name: "Your Deck", exact: true })
    ).toHaveCount(0)
    await page.getByText("Choose opponent Key Pokémon", { exact: true }).click()
    await page
      .getByRole("searchbox", { name: "Search opponent Key Pokémon" })
      .fill("E2E Dusknoir")
    await page
      .getByRole("button", { name: "Select E2E Dusknoir", exact: true })
      .click()
    await page
      .getByLabel("Opponent Deck name (optional)")
      .fill("Dusknoir build")
    await page.getByRole("button", { name: "Me", exact: true }).click()
    await expect(
      page.getByRole("button", { name: "Me", exact: true })
    ).toHaveAttribute("aria-pressed", "true")
    await page.getByRole("button", { name: "Opponent", exact: true }).click()
    await expect(
      page.getByRole("button", { name: "Me", exact: true })
    ).toHaveAttribute("aria-pressed", "false")
    await page.getByRole("button", { name: "Opponent", exact: true }).click()
    await page.getByRole("button", { name: "Win", exact: true }).click()
    await page.getByRole("button", { name: "Win", exact: true }).click()
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await group
      .getByRole("button", { name: "Round 1 · Dusknoir build", exact: true })
      .click()
    await page.reload()
    await expect(
      page.getByRole("button", { name: "Me", exact: true })
    ).toHaveAttribute("aria-pressed", "false")
    await expect(
      page.getByRole("button", { name: "Opponent", exact: true })
    ).toHaveAttribute("aria-pressed", "false")
    await expect(
      page.getByRole("button", { name: "Win", exact: true })
    ).toHaveAttribute("aria-pressed", "false")
    await page.getByRole("button", { name: "Opponent", exact: true }).focus()
    await page.keyboard.press("Space")
    await expect(
      page.getByRole("button", { name: "Opponent", exact: true })
    ).toHaveAttribute("aria-pressed", "true")
    await expect(
      page.getByRole("button", { name: "Draw", exact: true })
    ).toHaveCount(0)
    await page.getByRole("button", { name: "Double Loss", exact: true }).click()
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await expect(
      group.locator("li").first().getByText("Double Loss", { exact: true })
    ).toHaveCount(2)
    await expect(
      group.locator("li").nth(1).getByText("In Progress", { exact: true })
    ).toHaveCount(2)
    await group
      .getByRole("button", { name: "Round 1 · Dusknoir build", exact: true })
      .click()
    // Correct the finished Round; the result can change but not be cleared.
    const doubleLoss = page.getByRole("button", {
      name: "Double Loss",
      exact: true,
    })
    await doubleLoss.click()
    await expect(doubleLoss).toHaveAttribute("aria-pressed", "true")
    await page.getByRole("button", { name: "Win", exact: true }).click()
    await page.getByLabel("Notes (optional)").fill("Corrected after review.")
    await page
      .getByLabel("Opponent Deck name (optional)")
      .fill("Corrected build")
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await group
      .getByRole("button", { name: "Round 1 · Corrected build", exact: true })
      .click()
    await page.reload()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Corrected after review."
    )
    await expect(
      page.getByRole("button", { name: "Win", exact: true })
    ).toHaveAttribute("aria-pressed", "true")
    await doubleLoss.click()
    await page.getByRole("button", { name: "Save Round", exact: true }).click()

    // Editing the saved Deck must not change what the Event recorded.
    const decksResponse = await eventApi(page, "/decks?limit=100")
    const builds = z
      .object({
        data: z.array(z.object({ id: z.string(), displayName: z.string() })),
      })
      .parse(decksResponse.body)
      .data.filter((deck) => deck.displayName === deckName)
    expect(builds).toHaveLength(2)
    const editedName = "Edited " + randomUUID()
    for (const build of builds) {
      const response = await eventApi(page, "/decks/" + build.id, "PUT", {
        nameOverride: editedName,
        keyPokemonCardIds: [card!.id],
      })
      expect(response.status).toBe(200)
    }
    const renamed = "Renamed " + randomUUID()
    await group.getByRole("button", { name: "Edit Event", exact: true }).click()
    await page.getByLabel("Event name", { exact: true }).fill(renamed)
    await page.getByLabel("Event date", { exact: true }).fill("2099-01-03")
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    const renamedGroup = eventGroup(page, renamed)
    await expect(renamedGroup.locator("summary")).toContainText(
      "Played with " + deckName
    )
    await expect(renamedGroup.locator("summary")).toContainText("2099-01-03")

    await renamedGroup
      .getByRole("button", { name: "Edit Event", exact: true })
      .click()
    await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
    await page
      .getByRole("option", { name: editedName + " · Build 1", exact: true })
      .click()
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await page.getByRole("button", { name: "Cancel", exact: true }).click()
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await page
      .getByRole("button", { name: "Replace Deck", exact: true })
      .click()
    await page.reload()
    await expect(renamedGroup.locator("summary")).toContainText(
      "Played with " + editedName
    )

    // Restore the names the rest of this flow looks for.
    await renamedGroup
      .getByRole("button", { name: "Edit Event", exact: true })
      .click()
    await page.getByLabel("Event name", { exact: true }).fill(name)
    await page.getByLabel("Event date", { exact: true }).fill("2099-01-02")
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(group).toBeVisible()
    for (const build of builds) {
      const response = await eventApi(page, "/decks/" + build.id, "PUT", {
        nameOverride: deckName,
        keyPokemonCardIds: [card!.id],
      })
      expect(response.status).toBe(200)
    }

    await group
      .getByRole("button", { name: "Round 2 · Unknown", exact: true })
      .click()
    await page.getByRole("button", { name: "Win", exact: true }).click()
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await group.getByRole("button", { name: "Add Round", exact: true }).click()
    await page.getByRole("button", { name: "Loss", exact: true }).click()
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await expect(
      group.locator("li").nth(1).getByText("Win", { exact: true })
    ).toHaveCount(2)
    await expect(
      group.locator("li").nth(2).getByText("Loss", { exact: true })
    ).toHaveCount(2)
    await expectResultAccent(
      group.locator("li").first().getByText("Double Loss", { exact: true }),
      "red"
    )
    await expectResultAccent(
      group.locator("li").nth(1).getByText("Win", { exact: true }),
      "green"
    )
    await expectResultAccent(
      group.locator("li").nth(2).getByText("Loss", { exact: true }),
      "red"
    )
    await expect(group.locator("li").getByRole("button")).toHaveText([
      "Round 1 · Corrected build",
      "Round 2 · Unknown",
      "Round 3 · Unknown",
    ])

    const secondName = "Same day " + randomUUID()
    await page.getByRole("link", { name: "New Event", exact: true }).click()
    await page.getByLabel("Event name", { exact: true }).fill(secondName)
    await page.getByLabel("Event date", { exact: true }).fill("2099-01-02")
    await chooseEventDeck(page, deckName, 1)
    await page.getByRole("button", { name: "Save Event", exact: true }).click()
    await expect(eventGroup(page, secondName)).toBeVisible()
    await page.reload()
    const latest = eventGroup(page, secondName)
    await expect(latest).toHaveAttribute("open", "")
    await expect(latest).toContainText("No Rounds yet")
    await expect(group).not.toHaveAttribute("open", "")
    const summaries = page
      .getByRole("region", { name: "Events", exact: true })
      .locator("summary")
    await expect(summaries.first()).toContainText(secondName)
    await expect(summaries.nth(1)).toContainText(name)
    await group.locator("summary").focus()
    await page.keyboard.press("Enter")
    await expect(group).toHaveAttribute("open", "")
    await expect(latest).toHaveAttribute("open", "")
    await expect(group.getByText("Double Loss", { exact: true })).toHaveCount(2)
  })

  test("loads Event history incrementally and keeps expansion after a failed page", async ({
    page,
  }) => {
    const events = Array.from({ length: 25 }, (_, index) => ({
      id: "event-" + index,
      name: "History Event " + (index + 1),
      date: "2026-12-" + String(30 - index).padStart(2, "0"),
      createdAt: "2026-12-30T12:00:00Z",
      deck: {
        id: "saved-deck",
        displayName: "Recorded build",
        nameOverride: "",
        keyPokemon: ["E2E Dragapult ex"],
      },
      rounds: [],
    }))
    let failedPage = false
    await page.route("**/events?**", async (route) => {
      const number = Number(
        new URL(route.request().url()).searchParams.get("page") ?? 1
      )
      if (number === 2 && !failedPage) {
        failedPage = true
        await route.fulfill({
          status: 503,
          json: { detail: "Event page unavailable" },
        })
      } else
        await route.fulfill({
          json: {
            data: events.slice((number - 1) * 24, number * 24),
            meta: { page: number, limit: 24, total: 25 },
          },
        })
    })
    await signInAsTestUser(page)
    await page.goto("/matches")
    await expect(
      page.getByRole("status").filter({ hasText: "24 of 25 Events loaded" })
    ).toBeVisible()
    const first = eventGroup(page, "History Event 1")
    await expect(first).toHaveAttribute("open", "")
    await first.locator("summary").click()
    const second = eventGroup(page, "History Event 2")
    await second.locator("summary").click()
    await page.evaluate(() =>
      window.scrollTo(0, document.documentElement.scrollHeight)
    )
    await expect(page.getByRole("alert")).toContainText(
      "Event page unavailable"
    )
    await expect(
      page.getByRole("status").filter({ hasText: "24 of 25 Events loaded" })
    ).toBeVisible()
    await page
      .getByRole("button", { name: "Load more Events", exact: true })
      .click()
    await expect(
      page.getByRole("status").filter({ hasText: "25 of 25 Events loaded" })
    ).toBeVisible()
    await page.evaluate(() => window.scrollTo(0, 0))
    await expect(first).not.toHaveAttribute("open", "")
    await expect(second).toHaveAttribute("open", "")
  })
})
