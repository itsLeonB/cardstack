import { randomUUID } from "node:crypto"
import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "playwright/test"
import type { Locator, Page } from "playwright/test"
import { z } from "zod"
import type {
  DeckBody,
  CreateEventInputBody,
  CreateRoundInputBody,
  UpdateRoundInputBody,
  AddPlayedGameInputBody,
} from "../src/generated/models"
import {
  GetEventResponse,
  UpdateRoundResponse,
} from "../src/generated/endpoints/events/events.zod"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

async function eventApi(
  page: Page,
  path: string,
  method = "GET",
  body?:
    | DeckBody
    | CreateEventInputBody
    | CreateRoundInputBody
    | UpdateRoundInputBody
    | AddPlayedGameInputBody
) {
  await page.waitForFunction(() => Boolean(window.Clerk?.session))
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
      const text = await response.text()
      return { status: response.status, body: text ? JSON.parse(text) : null }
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
  // Real Events share one owner, so ordering checks must not race each other.
  test.describe.configure({ mode: "default" })
  test.use({ timezoneId: "America/Los_Angeles" })

  test("extends a Round to BO3 and removes games without losing saved details", async ({
    page,
  }) => {
    test.setTimeout(120_000)
    await signInAsTestUser(page)
    const catalog = await eventApi(
      page,
      "/catalog/cards?search=E2E%20Dragapult%20ex&limit=24"
    )
    expect(catalog.status).toBe(200)
    const card = z
      .object({ data: z.array(z.object({ id: z.string(), name: z.string() })) })
      .parse(catalog.body)
      .data.find((item) => item.name === "E2E Dragapult ex")
    expect(card).toBeDefined()
    const createdDeck = await eventApi(page, "/decks", "POST", {
      nameOverride: "BO3 Deck " + randomUUID(),
      keyPokemonCardIds: [card!.id],
    })
    expect(createdDeck.status, JSON.stringify(createdDeck.body)).toBe(201)
    const deckId = z
      .object({ data: z.object({ id: z.string() }) })
      .parse(createdDeck.body).data.id
    const name = "BO3 play " + randomUUID()
    const createdEvent = await eventApi(page, "/events", "POST", {
      creationKey: randomUUID(),
      name,
      date: "2099-12-01",
      deckId,
    })
    expect(createdEvent.status).toBe(201)
    const eventId = z
      .object({ data: z.object({ id: z.string() }) })
      .parse(createdEvent.body).data.id
    const createdRound = await eventApi(
      page,
      "/events/" + eventId + "/rounds",
      "POST",
      {
        creationKey: randomUUID(),
        firstPlayer: "owner",
        notes: "Game one saved notes",
        result: "win",
      }
    )
    expect(createdRound.status).toBe(201)
    try {
      await page.goto("/matches")
      const group = eventGroup(page, name)
      const openRound = async () => {
        await group
          .getByRole("button", { name: "Round 1 · Unknown", exact: true })
          .click()
        await expect(
          page.getByRole("heading", { name: "Round 1", exact: true })
        ).toBeVisible()
      }
      await openRound()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Game one saved notes"
      )
      let interrupted = false
      await page.route("**/events/*/rounds/*/games", async (route) => {
        if (route.request().method() === "POST" && !interrupted) {
          interrupted = true
          const response = await route.fetch()
          expect(response.status()).toBe(201)
          await route.abort("failed")
        } else await route.continue()
      })
      await page.getByRole("button", { name: "Add Game", exact: true }).click()
      await expect(page.getByRole("alert")).toContainText(
        "Save was not confirmed"
      )
      await page.reload()
      const editor = page.getByRole("region", { name: "Event editor" })
      await expect(editor.getByText("BO3 · 1–0", { exact: true })).toBeVisible()
      // Another tab completes Game 2 and adds Game 3 before the lost add is retried.
      const recorded = GetEventResponse.parse(
        (await eventApi(page, "/events/" + eventId)).body
      ).data.rounds![0]
      const roundPath = "/events/" + eventId + "/rounds/" + recorded.id
      const otherCorrection = await eventApi(page, roundPath, "PUT", {
        version: recorded.game.version,
        gameId: recorded.games![1].id,
        result: "loss",
        notes: "Other tab notes",
      })
      expect(otherCorrection.status).toBe(200)
      const corrected = UpdateRoundResponse.parse(otherCorrection.body).data
      expect(
        (
          await eventApi(page, roundPath + "/games", "POST", {
            version: corrected.game.version,
            creationKey: randomUUID(),
          })
        ).status
      ).toBe(201)
      await page.reload()
      await page
        .getByRole("button", { name: "Retry Add Game", exact: true })
        .click()
      await page.unroute("**/events/*/rounds/*/games")
      await expect(editor.getByText("BO3 · 1–1", { exact: true })).toBeVisible()
      await expect(
        editor.getByRole("button", {
          name: "Game 2 · Loss",
          exact: true,
        })
      ).toHaveAttribute("aria-pressed", "true")
      await expect(
        editor.getByRole("button", {
          name: "Game 2 · Loss",
          exact: true,
        })
      ).toBeFocused()
      await expect(
        page.getByRole("button", { name: "Double Loss", exact: true })
      ).toHaveCount(0)
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Other tab notes"
      )
      await page
        .getByRole("button", { name: "Game 3 · In Progress", exact: true })
        .click()
      await page
        .getByRole("button", { name: "Delete Game 3", exact: true })
        .click()
      await page
        .getByRole("alertdialog")
        .getByRole("button", { name: "Delete Game", exact: true })
        .click()
      await expect(
        page.getByRole("button", { name: "Game 2 · Loss", exact: true })
      ).toBeFocused()
      await page.getByLabel("Notes (optional)").fill("Game two separate notes")
      await page.getByRole("button", { name: "Opponent", exact: true }).click()
      await page.getByRole("button", { name: "Loss", exact: true }).click()
      await expect(
        page.getByRole("button", { name: "Add Game", exact: true })
      ).toBeDisabled()
      let correctionInterrupted = false
      await page.route("**/events/*/rounds/*", async (route) => {
        if (route.request().method() === "PUT" && !correctionInterrupted) {
          correctionInterrupted = true
          const response = await route.fetch()
          expect(response.status()).toBe(200)
          await route.abort("failed")
        } else await route.continue()
      })
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await expect(page.getByRole("alert")).toContainText(
        "Save was not confirmed"
      )
      await page.reload()
      await expect(
        page.getByRole("button", { name: "Game 2 · Loss", exact: true })
      ).toHaveAttribute("aria-pressed", "true")
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Game two separate notes"
      )
      await page
        .getByRole("button", { name: "Retry save", exact: true })
        .click()
      await page.unroute("**/events/*/rounds/*")
      await openRound()
      await page
        .getByRole("button", { name: "Game 2 · Loss", exact: true })
        .click()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Game two separate notes"
      )
      await page.getByRole("button", { name: "Add Game", exact: true }).click()
      await expect(editor.getByText("BO3 · 1–1", { exact: true })).toBeVisible()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue("")
      await page.getByLabel("Notes (optional)").fill("Deciding game")
      await page.getByRole("button", { name: "Win", exact: true }).click()
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await openRound()
      await expect(editor.getByText("BO3 · 2–1", { exact: true })).toBeVisible()
      await page.reload()
      await expect(editor.getByText("BO3 · 2–1", { exact: true })).toBeVisible()
      await page.setViewportSize({ width: 1280, height: 900 })
      await page.setViewportSize({ width: 390, height: 844 })
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= window.innerWidth
        )
      ).toBe(true)
      await page.setViewportSize({ width: 1280, height: 900 })
      await page
        .getByRole("button", { name: "Game 2 · Loss", exact: true })
        .click()
      await page.getByRole("button", { name: "Win", exact: true }).click()
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await expect(editor.getByRole("alert")).toContainText(/game 3/i)
      await expect(
        page.getByRole("button", { name: "Win", exact: true })
      ).toHaveAttribute("aria-pressed", "true")
      // The rejected correction leaves all saved games unchanged.
      await page.reload()
      await expect(editor.getByText("BO3 · 2–1", { exact: true })).toBeVisible()
      await page
        .getByRole("button", { name: "Game 3 · Win", exact: true })
        .click()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Deciding game"
      )
      await page
        .getByRole("button", { name: "Delete Game 3", exact: true })
        .click()
      const dialog = page.getByRole("alertdialog")
      await expect(
        dialog.getByRole("button", { name: "Cancel", exact: true })
      ).toBeFocused()
      await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Deciding game"
      )
      await page
        .getByRole("button", { name: "Delete Game 3", exact: true })
        .click()
      await dialog
        .getByRole("button", { name: "Delete Game", exact: true })
        .click()
      await expect(editor.getByText("BO3 · 1–1", { exact: true })).toBeVisible()
      await page
        .getByRole("button", { name: "Game 1 · Win", exact: true })
        .click()
      await page
        .getByRole("button", { name: "Delete Game 1", exact: true })
        .click()
      await dialog
        .getByRole("button", { name: "Delete Game", exact: true })
        .click()
      await expect(editor.getByText("BO1 · 0–1", { exact: true })).toBeVisible()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Game two separate notes"
      )
      await expect(
        page.getByRole("button", { name: "Opponent", exact: true })
      ).toHaveAttribute("aria-pressed", "true")
      await expect(
        page.getByRole("button", { name: "Delete Game 1", exact: true })
      ).toBeDisabled()
      await page.reload()
      await expect(editor.getByText("BO1 · 0–1", { exact: true })).toBeVisible()
      await expect(page.getByLabel("Notes (optional)")).toHaveValue(
        "Game two separate notes"
      )
      await page
        .getByRole("button", { name: "Double Loss", exact: true })
        .click()
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await openRound()
      await expect(
        page.getByRole("button", { name: "Add Game", exact: true })
      ).toBeDisabled()
      await expect(editor).toContainText("Correct Game 1’s Double Loss")
      await page.getByRole("button", { name: "Win", exact: true }).click()
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await openRound()
      await page.getByRole("button", { name: "Add Game", exact: true }).click()
      await page.getByRole("button", { name: "Win", exact: true }).click()
      await page
        .getByRole("button", { name: "Save Round", exact: true })
        .click()
      await openRound()
      await expect(editor.getByText("BO3 · 2–0", { exact: true })).toBeVisible()
      await expect(
        page.getByRole("button", { name: "Add Game", exact: true })
      ).toBeDisabled()
      expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([])
    } finally {
      const saved = await eventApi(page, "/events/" + eventId)
      expect(saved.status).toBe(200)
      const counts = z
        .object({
          data: z.object({
            roundCount: z.number(),
            playedGameCount: z.number(),
          }),
        })
        .parse(saved.body).data
      expect(
        (
          await eventApi(
            page,
            "/events/" +
              eventId +
              "?roundCount=" +
              counts.roundCount +
              "&playedGameCount=" +
              counts.playedGameCount,
            "DELETE"
          )
        ).status
      ).toBe(204)
      expect((await eventApi(page, "/decks/" + deckId, "DELETE")).status).toBe(
        204
      )
    }
  })

  test("archives and restores Decks without losing Event play", async ({
    page,
  }) => {
    test.setTimeout(120_000)
    await signInAsTestUser(page)
    const catalog = await eventApi(
      page,
      "/catalog/cards?search=E2E%20Dragapult%20ex&limit=24"
    )
    expect(catalog.status).toBe(200)
    const card = z
      .object({ data: z.array(z.object({ id: z.string(), name: z.string() })) })
      .parse(catalog.body)
      .data.find((item) => item.name === "E2E Dragapult ex")
    expect(card).toBeDefined()
    const deckName = "Lifecycle " + randomUUID()
    const deckResponse = await eventApi(page, "/decks", "POST", {
      nameOverride: deckName,
      keyPokemonCardIds: [card!.id],
    })
    expect(deckResponse.status).toBe(201)
    const deck = z
      .object({ data: z.object({ id: z.string() }) })
      .parse(deckResponse.body).data
    const availableName = "Available " + randomUUID()
    expect(
      (
        await eventApi(page, "/decks", "POST", {
          nameOverride: availableName,
          keyPokemonCardIds: [card!.id],
        })
      ).status
    ).toBe(201)
    const name = "Archived play " + randomUUID()
    const created = await eventApi(page, "/events", "POST", {
      creationKey: randomUUID(),
      name,
      date: "2099-02-01",
      deckId: deck.id,
    })
    expect(created.status).toBe(201)
    const eventId = z
      .object({ data: z.object({ id: z.string() }) })
      .parse(created.body).data.id

    await page.goto("/matches")
    await page.getByRole("link", { name: "New Event", exact: true }).click()
    await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
    await expect(
      page.getByRole("option", { name: deckName, exact: true })
    ).toBeVisible()
    await page.keyboard.press("Escape")
    await expect(page.getByRole("listbox")).toBeHidden()
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()
    await page.getByRole("link", { name: "Decks", exact: true }).click()
    const row = page
      .getByRole("listitem")
      .filter({ has: page.getByRole("link", { name: deckName, exact: true }) })
    await expect(row).toBeVisible()
    const bounds = await row.boundingBox()
    expect(bounds).not.toBeNull()
    await row.click({
      position: { x: bounds!.width - 24, y: bounds!.height - 24 },
    })
    await expect(page.getByLabel("Deck name (optional)")).toHaveValue(deckName)
    await page.getByRole("link", { name: "Cancel", exact: true }).click()
    await row.getByRole("button", { name: "Archive", exact: true }).click()
    await expect(row.getByText("Archived", { exact: true })).toBeVisible()
    await expect(
      row.getByRole("button", { name: "Restore", exact: true })
    ).toBeVisible()
    await row.getByRole("button", { name: "Delete", exact: true }).click()
    const dialog = page.getByRole("alertdialog")
    await expect(
      dialog.getByRole("button", { name: "Cancel", exact: true })
    ).toBeFocused()
    await dialog
      .getByRole("button", { name: "Delete Deck", exact: true })
      .click()
    await expect(dialog.getByRole("alert")).toContainText("archive it instead")
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()

    let releaseChoices!: () => void
    const pausedChoices = new Promise<void>((resolve) => {
      releaseChoices = resolve
    })
    await page.route("**/decks?**", async (route) => {
      if (
        new URL(route.request().url()).searchParams.get("includeArchived") ===
        "false"
      )
        await pausedChoices
      await route.continue()
    })
    try {
      await page.getByRole("link", { name: "Matches", exact: true }).click()
      const requested = page.waitForRequest((request) => {
        const url = new URL(request.url())
        return (
          url.pathname === "/decks" &&
          url.searchParams.get("includeArchived") === "false"
        )
      })
      await page.getByRole("link", { name: "New Event", exact: true }).click()
      await requested
      const picker = page.getByRole("combobox", {
        name: "Your Deck",
        exact: true,
      })
      await expect(picker).toContainText("Loading Decks")
      await picker.click()
      await expect(page.getByRole("listbox")).toBeVisible()
      await expect(
        page.getByRole("option", { name: deckName, exact: true })
      ).toHaveCount(0)
      releaseChoices()
      await expect(
        page.getByRole("option", { name: availableName, exact: true })
      ).toBeVisible()
      await expect(
        page.getByRole("option", { name: deckName, exact: true })
      ).toHaveCount(0)
      await page.keyboard.press("Escape")
      await expect(page.getByRole("listbox")).toBeHidden()
      await page
        .getByRole("button", { name: "Back to Events", exact: true })
        .click()
    } finally {
      releaseChoices()
      await page.unroute("**/decks?**")
    }
    const group = eventGroup(page, name)
    await expect(group).toContainText(deckName)
    await group.getByRole("button", { name: "Add Round", exact: true }).click()
    await page
      .getByLabel("Notes (optional)")
      .fill("Played with the recorded archived Deck")
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await expect(
      group.getByRole("button", { name: "Round 1 · Unknown", exact: true })
    ).toBeVisible()
    await page.reload()
    await group
      .getByRole("button", { name: "Round 1 · Unknown", exact: true })
      .click()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Played with the recorded archived Deck"
    )
    await page.getByLabel("Notes (optional)").fill("Corrected archived play")
    await page.getByRole("button", { name: "Save Round", exact: true }).click()
    await group
      .getByRole("button", { name: "Round 1 · Unknown", exact: true })
      .click()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Corrected archived play"
    )
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()
    await group.getByRole("button", { name: "Edit Event", exact: true }).click()
    await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
    await expect(
      page.getByRole("option", {
        name: "Keep recorded: " + deckName,
        exact: true,
      })
    ).toBeVisible()
    await expect(
      page.getByRole("option", { name: deckName, exact: true })
    ).toHaveCount(0)
    await page.keyboard.press("Escape")
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()

    await page.goto("/decks")
    await row.getByRole("button", { name: "Restore", exact: true }).click()
    await expect(
      row.getByRole("button", { name: "Archive", exact: true })
    ).toBeVisible()
    await page.goto("/matches")
    await page.getByRole("link", { name: "New Event", exact: true }).click()
    await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
    await expect(
      page.getByRole("option", { name: deckName, exact: true })
    ).toBeVisible()
    await page.keyboard.press("Escape")
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()

    const unusedName = "Unused " + randomUUID()
    expect(
      (
        await eventApi(page, "/decks", "POST", {
          nameOverride: unusedName,
          keyPokemonCardIds: [card!.id],
        })
      ).status
    ).toBe(201)
    await page.goto("/decks")
    const unused = page.getByRole("listitem").filter({
      has: page.getByRole("link", { name: unusedName, exact: true }),
    })
    await unused.getByRole("button", { name: "Delete", exact: true }).click()
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await expect(unused).toBeVisible()
    await unused.getByRole("button", { name: "Delete", exact: true }).click()
    await dialog
      .getByRole("button", { name: "Delete Deck", exact: true })
      .click()
    await expect(unused).toHaveCount(0)
    await page.reload()
    await expect(unused).toHaveCount(0)
    expect(
      (
        await eventApi(
          page,
          `/events/${eventId}?roundCount=1&playedGameCount=1`,
          "DELETE"
        )
      ).status
    ).toBe(204)
  })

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
    const name = page.getByLabel("Event name", { exact: true })
    const deck = page.getByRole("combobox", { name: "Your Deck", exact: true })
    await expect(name).toHaveAttribute("aria-invalid", "false")
    await name.fill("   ")
    await name.press("Tab")
    await expect(
      page.getByText("Enter an Event name.", { exact: true })
    ).toBeVisible()
    await expect(name).toHaveAccessibleDescription("Enter an Event name.")
    await name.fill("Corrected Event")
    await expect(
      page.getByText("Enter an Event name.", { exact: true })
    ).toHaveCount(0)
    await page.getByRole("button", { name: "Save Event", exact: true }).click()
    await expect(deck).toBeFocused()
    await expect(deck).toHaveAttribute("aria-invalid", "true")
    await expect(
      page.getByText("Choose a personal Deck.", { exact: true })
    ).toBeVisible()
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 844 })
      for (const colorScheme of ["light", "dark"] as const) {
        await page.emulateMedia({ colorScheme })
        await expect(page.locator("html")).toHaveClass(new RegExp(colorScheme))
        await page.evaluate(() =>
          Promise.all(
            document
              .getAnimations()
              .filter(
                (animation) =>
                  animation.effect?.getComputedTiming().iterations !== Infinity
              )
              .map((animation) => animation.finished.catch(() => {}))
          )
        )
        expect(
          (
            await new AxeBuilder({ page })
              .include('[aria-label="Event editor"]')
              .analyze()
          ).violations
        ).toEqual([])
        expect(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= window.innerWidth
          )
        ).toBe(true)
      }
    }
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
    ).toContainText("Event date: January 2, 2099")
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
    // Correct the finished Round and verify the saved details after reload.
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
    await page.getByRole("button", { name: "Double Loss", exact: true }).click()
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
    await expect(renamedGroup.locator("summary")).toContainText(
      "January 3, 2099"
    )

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
    await expect(
      page.getByRole("region", { name: "Event editor" })
    ).toHaveCount(0)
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
    await expect(
      group.locator("li").getByRole("button", { name: /^Round / })
    ).toHaveText([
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

  test("filters saved Decks and safely deletes Rounds and Events", async ({
    page,
  }) => {
    test.setTimeout(120_000)
    await signInAsTestUser(page)
    const cards = await eventApi(
      page,
      "/catalog/cards?search=E2E%20Dragapult%20ex&limit=24"
    )
    expect(cards.status).toBe(200)
    const cardId = z
      .object({ data: z.array(z.object({ id: z.string(), name: z.string() })) })
      .parse(cards.body)
      .data.find((card) => card.name === "E2E Dragapult ex")!.id
    const deckName = "History Deck " + randomUUID()
    const deckIds: string[] = []
    for (let index = 0; index < 2; index++) {
      const response = await eventApi(page, "/decks", "POST", {
        nameOverride: deckName,
        keyPokemonCardIds: [cardId],
      })
      expect(response.status).toBe(201)
      deckIds.push(
        z.object({ data: z.object({ id: z.string() }) }).parse(response.body)
          .data.id
      )
    }
    const prefix = "History " + randomUUID()
    const events: { id: string; name: string }[] = []
    for (const [suffix, deckId, date] of [
      ["Older", deckIds[0], "2099-02-01"],
      ["Other build", deckIds[1], "2099-02-02"],
      ["Latest", deckIds[0], "2099-02-02"],
      ["Empty", deckIds[0], "2099-01-01"],
    ]) {
      const name = prefix + " " + suffix
      const response = await eventApi(page, "/events", "POST", {
        name,
        date,
        deckId,
        creationKey: randomUUID(),
      })
      expect(response.status).toBe(201)
      events.push({
        id: z
          .object({ data: z.object({ id: z.string() }) })
          .parse(response.body).data.id,
        name,
      })
    }
    for (let index = 0; index < 3; index++) {
      const response = await eventApi(
        page,
        "/events/" + events[2].id + "/rounds",
        "POST",
        {
          creationKey: randomUUID(),
          opponentNameOverride: "",
          opponentKeyPokemon: [],
          firstPlayer: "unknown",
          notes: "Saved game " + (index + 1),
          result: index === 1 ? undefined : "win",
        }
      )
      expect(response.status).toBe(201)
    }
    for (const event of events.slice(0, 2)) {
      const response = await eventApi(
        page,
        "/events/" + event.id + "/rounds",
        "POST",
        {
          creationKey: randomUUID(),
          opponentNameOverride: "",
          opponentKeyPokemon: [],
          firstPlayer: "unknown",
          notes: "Unrelated game",
          result: "win",
        }
      )
      expect(response.status).toBe(201)
    }
    await page.goto("/matches")
    const latest = eventGroup(page, events[2].name)
    await expect(latest).toHaveAttribute("open", "")
    await expect(eventGroup(page, events[1].name)).not.toHaveAttribute(
      "open",
      ""
    )
    const summaries = page
      .getByRole("region", { name: "Events", exact: true })
      .locator("summary")
    await expect(summaries.first()).toContainText(events[2].name)
    await expect(summaries.nth(1)).toContainText(events[1].name)
    await expect(summaries.nth(2)).toContainText(events[0].name)
    await page
      .getByRole("combobox", { name: "Filter by Deck", exact: true })
      .click()
    await page
      .getByRole("option", { name: deckName + " · Build 2", exact: true })
      .click()
    await expect(eventGroup(page, events[1].name)).toHaveCount(0)
    await expect(eventGroup(page, events[3].name)).toHaveCount(0)
    await page
      .getByRole("combobox", { name: "Round status", exact: true })
      .click()
    await page.getByRole("option", { name: "In Progress", exact: true }).click()
    await expect(eventGroup(page, events[0].name)).toHaveCount(0)
    await expect(latest.getByRole("button", { name: /^Round / })).toHaveText([
      "Round 2 · Unknown",
    ])
    await expect(latest).toHaveAttribute("open", "")
    await latest
      .getByRole("button", { name: "Round 2 · Unknown", exact: true })
      .click()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Saved game 2"
    )
    await page.getByRole("link", { name: "New Event", exact: true }).click()
    await expect(page.getByLabel("Event name", { exact: true })).toBeVisible()
    const newEventSearch = new URL(page.url()).searchParams
    expect(newEventSearch.get("deckId")).toBe(deckIds[0])
    expect(newEventSearch.get("status")).toBe("in_progress")
    expect(newEventSearch.get("newEvent")).toBe("true")
    for (const key of ["eventId", "roundId", "editEvent"])
      expect(newEventSearch.has(key)).toBe(false)
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()
    await expect(
      page.getByRole("combobox", { name: "Round status", exact: true })
    ).toContainText("In Progress")
    const dialog = page.getByRole("alertdialog")
    await latest
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog).toContainText("3 Rounds and 3 Played Games")
    expect(
      (await new AxeBuilder({ page }).include("[role=alertdialog]").analyze())
        .violations
    ).toEqual([])
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await latest
      .getByRole("button", { name: "Delete Round 2", exact: true })
      .click()
    await expect(dialog).toContainText("1 Played Game")
    await expect(dialog).toContainText("Later Rounds will be renumbered")
    await expect(
      dialog.getByRole("button", { name: "Cancel", exact: true })
    ).toBeFocused()
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await expect(
      latest.getByRole("button", { name: "Round 2 · Unknown", exact: true })
    ).toBeVisible()
    await page
      .getByRole("combobox", { name: "Round status", exact: true })
      .click()
    await page.getByRole("option", { name: "All Rounds", exact: true }).click()
    await latest
      .getByRole("button", { name: "Round 3 · Unknown", exact: true })
      .click()
    await page.getByLabel("Notes (optional)").fill("Unsaved after renumbering")
    await page
      .getByRole("combobox", { name: "Round status", exact: true })
      .click()
    await page.getByRole("option", { name: "In Progress", exact: true }).click()
    await latest
      .getByRole("button", { name: "Delete Round 2", exact: true })
      .click()
    await dialog
      .getByRole("button", { name: "Delete Round", exact: true })
      .click()
    await expect(
      page.getByRole("heading", { name: "Round 2", exact: true })
    ).toBeVisible()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Unsaved after renumbering"
    )
    await page
      .getByRole("button", { name: "Back to Events", exact: true })
      .click()
    await expect(
      page.getByText("No Events match these filters.", { exact: true })
    ).toBeVisible()
    await page.reload()
    await expect(
      page.getByText("No Events match these filters.", { exact: true })
    ).toBeVisible()
    await page
      .getByRole("button", { name: "Clear filters", exact: true })
      .click()
    await expect(latest).toHaveAttribute("open", "")
    await latest
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog).toContainText("2 Rounds and 2 Played Games")
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await expect(latest).toBeVisible()
    await latest
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await page.route("**/events/" + events[2].id + "?**", async (route) => {
      if (route.request().method() === "DELETE")
        await route.fulfill({
          status: 503,
          json: { detail: "Deletion unavailable" },
        })
      else await route.continue()
    })
    await dialog
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog.getByRole("alert")).toContainText(
      "Deletion unavailable"
    )
    await page.unroute("**/events/" + events[2].id + "?**")
    await dialog
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(latest).toHaveCount(0)
    await page.reload()
    await expect(latest).toHaveCount(0)
    const empty = eventGroup(page, events[3].name)
    await empty.locator("summary").click()
    await empty
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog).toContainText("0 Rounds and 0 Played Games")
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await expect(empty).toBeVisible()
    await empty
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    const added = await eventApi(
      page,
      "/events/" + events[3].id + "/rounds",
      "POST",
      {
        creationKey: randomUUID(),
        firstPlayer: "unknown",
        notes: "Added after confirmation opened",
      }
    )
    expect(added.status).toBe(201)
    await dialog
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog.getByRole("alert")).toContainText("event changed")
    await expect(dialog).toContainText("0 Rounds and 0 Played Games")
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await expect(
      empty.getByRole("button", { name: "Round 1 · Unknown", exact: true })
    ).toBeVisible()
    await empty
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog).toContainText("1 Round and 1 Played Game")
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
    await empty
      .getByRole("button", { name: "Delete Round 1", exact: true })
      .click()
    await dialog
      .getByRole("button", { name: "Delete Round", exact: true })
      .click()
    await expect(empty).toContainText("No Rounds yet")
    await empty
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(dialog).toContainText("0 Rounds and 0 Played Games")
    await dialog
      .getByRole("button", { name: "Delete Event", exact: true })
      .click()
    await expect(empty).toHaveCount(0)
    await page.reload()
    await expect(empty).toHaveCount(0)
    await expect(eventGroup(page, events[0].name)).toBeVisible()
    await expect(eventGroup(page, events[1].name)).toBeVisible()
  })

  test("loads Event history incrementally and keeps expansion after a failed page", async ({
    page,
  }) => {
    const events = Array.from({ length: 25 }, (_, index) => ({
      id: "event-" + index,
      name: "History Event " + (index + 1),
      date: "2026-12-" + String(30 - index).padStart(2, "0"),
      createdAt: "2026-12-30T12:00:00Z",
      roundCount: 0,
      playedGameCount: 0,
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
