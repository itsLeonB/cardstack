import { randomUUID } from "node:crypto"
import { test, expect } from "playwright/test"
import AxeBuilder from "@axe-core/playwright"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

test.describe("Played Matches", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()

  test("records, reloads, resumes and explicitly finishes a private Match", async ({
    page,
  }) => {
    test.setTimeout(60_000)
    await signInAsTestUser(page)
    const deckName = `Match Deck ${randomUUID()}`
    await page.goto("/decks/new")
    await page
      .getByRole("searchbox", { name: "Search Key Pokémon" })
      .fill("E2E Dragapult ex")
    await page
      .getByRole("button", { name: "Select E2E Dragapult ex", exact: true })
      .click()
    await page.getByLabel("Deck name (optional)").fill(deckName)
    await page.getByRole("button", { name: "Create Deck", exact: true }).click()
    await expect(page).toHaveURL(/\/decks$/)

    await page.goto("/decks/new")
    await page
      .getByRole("searchbox", { name: "Search Key Pokémon" })
      .fill("E2E Dragapult ex")
    await page
      .getByRole("button", { name: "Select E2E Dragapult ex", exact: true })
      .click()
    await page.getByLabel("Deck name (optional)").fill(deckName)
    await page.getByRole("button", { name: "Create Deck", exact: true }).click()
    await expect(page).toHaveURL(/\/decks$/)
    await page.goto("/matches/new")
    const date = page.getByLabel("Played date")
    await date.fill("")
    await expect(date).toHaveAttribute("aria-invalid", "false")
    await page.getByLabel("Event name (optional)").focus()
    await expect(date).toHaveAttribute("aria-invalid", "true")
    await page.getByRole("button", { name: "Save Match", exact: true }).click()
    const deck = page.getByRole("combobox", { name: "Your Deck", exact: true })
    await expect(deck).toBeFocused()
    await expect(deck).toHaveAccessibleDescription(
      "Choose your Deck before saving."
    )
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 844 })
      for (const colorScheme of ["light", "dark"] as const) {
        await page.emulateMedia({ colorScheme })
        await expect(page.locator("html")).toHaveCSS(
          "color-scheme",
          colorScheme
        )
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
          (await new AxeBuilder({ page }).include("form").analyze()).violations
        ).toEqual([])
        expect(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= window.innerWidth
          )
        ).toBe(true)
      }
    }
    await page.emulateMedia({ colorScheme: "light" })
    await page.getByRole("combobox", { name: "Your Deck", exact: true }).click()
    const deckOptions = page.getByRole("option", {
      name: new RegExp(`^${deckName} · `),
    })
    await expect(deckOptions).toHaveCount(2)
    const labels = await deckOptions.allTextContents()
    expect(new Set(labels).size).toBe(2)
    await deckOptions.first().click()
    await page.getByLabel("Played date").fill("2026-12-28")
    await page.getByLabel("Event name (optional)").fill("Sunday League")
    await page
      .getByLabel("Notes (optional)")
      .fill("Saved before entering opponent details.")
    let interruptedFirstSave = true
    let firstMatchId: string | undefined
    await page.route("**/matches", async (route) => {
      if (route.request().method() === "POST" && interruptedFirstSave) {
        interruptedFirstSave = false
        const response = await route.fetch()
        expect(response.status()).toBe(201)
        firstMatchId = (await response.json()).data.id
        await route.abort("failed")
      } else {
        await route.continue()
      }
    })
    await page.getByRole("button", { name: "Save Match", exact: true }).click()
    await expect(page.getByRole("alert")).toContainText(
      "Save was not confirmed"
    )
    await expect(page.getByLabel("Notes (optional)")).toBeDisabled()
    await page.reload()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Saved before entering opponent details."
    )
    await expect(page.getByLabel("Notes (optional)")).toBeDisabled()
    await page.getByRole("button", { name: "Retry save", exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/matches/${firstMatchId}$`))
    await page.unroute("**/matches")
    const matchUrl = page.url()
    await page.getByText("Earlier standalone Matches", { exact: true }).click()
    await expect(
      page.getByRole("region", { name: "Match history" }).getByRole("link", {
        name: new RegExp(`${deckName}.*Unknown Key Pokémon`),
      })
    ).toBeVisible()
    await page.reload()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Saved before entering opponent details."
    )
    await expect(
      page.getByText("In Progress", { exact: true }).last()
    ).toBeVisible()

    let failSave = true
    await page.route("**/matches/*", async (route) => {
      if (route.request().method() === "PUT" && failSave) {
        failSave = false
        await route.fulfill({
          status: 503,
          json: { detail: "Could not save this Match." },
        })
      } else {
        await route.continue()
      }
    })
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(page.getByRole("alert")).toContainText(
      "Could not save this Match"
    )
    await expect(
      page.getByRole("combobox", { name: "Result", exact: true })
    ).toHaveAttribute("aria-invalid", "false")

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
    await page.getByRole("combobox", { name: "Who went first" }).click()
    await page.getByRole("option", { name: "Opponent", exact: true }).click()
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(
      page.getByRole("status").filter({ hasText: "Match saved" })
    ).toBeVisible()
    await page.reload()
    await expect(page.getByLabel("Opponent Deck name (optional)")).toHaveValue(
      "Dusknoir build"
    )
    await expect(
      page.getByRole("combobox", { name: "Who went first" })
    ).toContainText("Opponent")

    const secondTab = await page.context().newPage()
    await secondTab.goto(matchUrl)
    await secondTab
      .getByLabel("Notes (optional)")
      .fill("Newer notes from another tab")
    await secondTab
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(
      secondTab.getByRole("status").filter({ hasText: "Match saved" })
    ).toBeVisible()
    await page.getByRole("combobox", { name: "Result", exact: true }).click()
    await page.getByRole("option", { name: "Loss", exact: true }).click()
    await page
      .getByRole("button", { name: "Finish Match", exact: true })
      .click()
    await expect(page.getByRole("alert")).toContainText(
      "changed in another tab"
    )
    await secondTab.reload()
    await expect(secondTab.getByLabel("Notes (optional)")).toHaveValue(
      "Newer notes from another tab"
    )
    await secondTab.close()
    await page
      .getByRole("link", { name: "Back to Matches", exact: true })
      .last()
      .click()
    await page.getByText("Earlier standalone Matches", { exact: true }).click()
    await page
      .getByRole("link", { name: new RegExp(`${deckName}.*Dusknoir build`) })
      .click()
    await expect(page.getByLabel("Notes (optional)")).toHaveValue(
      "Newer notes from another tab"
    )

    await page
      .getByRole("button", { name: "Finish Match", exact: true })
      .click()
    await expect(page.getByRole("alert")).toContainText(
      "Choose Win, Loss or Double Loss"
    )
    await expect(
      page.getByRole("combobox", { name: "Result", exact: true })
    ).toBeFocused()
    await page.getByRole("combobox", { name: "Result", exact: true }).click()
    await expect(
      page.getByRole("option", { name: "Draw", exact: true })
    ).toHaveCount(0)
    await page.getByRole("option", { name: "Double Loss", exact: true }).click()
    await page.getByLabel("Notes (optional)").fill("")
    await page
      .getByRole("button", { name: "Finish Match", exact: true })
      .click()
    await expect(
      page.getByRole("heading", { name: "Double Loss", exact: true })
    ).toBeVisible()
    await page.reload()
    await expect(
      page.getByRole("heading", { name: "Double Loss", exact: true })
    ).toBeVisible()
    await expect(
      page.getByRole("button", { name: "Save changes", exact: true })
    ).toHaveCount(0)
    await expect(
      page.getByText("Dusknoir build", { exact: true }).last()
    ).toBeVisible()
    await expect(
      page.getByText("E2E Dusknoir", { exact: true }).last()
    ).toBeVisible()
    await page.goto("/matches")
    await page.getByText("Earlier standalone Matches", { exact: true }).click()
    await page
      .getByRole("link", { name: new RegExp(`${deckName}.*Dusknoir build`) })
      .click()
    await expect(page).toHaveURL(matchUrl)
  })
})
