import { randomUUID } from "node:crypto"
import { test, expect } from "playwright/test"
import {
  SIGNED_IN_TAG,
  signInAsTestUser,
  useSignedInSuite,
} from "./support/clerk-auth"

test.describe("Personal Decks", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()

  test("creates a private Deck, reloads it and edits its name and Key Pokémon", async ({
    page,
  }) => {
    await signInAsTestUser(page)
    await page.goto("/decks")
    await page.getByRole("link", { name: "New Deck" }).click()
    await page.getByRole("button", { name: "Create Deck", exact: true }).click()
    await expect(page.getByRole("alert")).toContainText(
      "Choose at least one Key Pokémon"
    )

    const search = page.getByRole("searchbox", { name: "Search Key Pokémon" })
    await search.fill("E2E Dragapult ex")
    await page
      .getByRole("button", { name: "Select E2E Dragapult ex", exact: true })
      .click()
    await search.fill("E2E Dusknoir")
    await page
      .getByRole("button", { name: "Select E2E Dusknoir", exact: true })
      .click()
    await search.fill("E2E Budew")
    await page
      .getByRole("button", { name: "Select E2E Budew", exact: true })
      .click()
    await page.getByRole("button", { name: "Create Deck", exact: true }).click()
    await expect(page).toHaveURL(/\/decks$/)

    const defaultName = "E2E Dragapult ex / E2E Dusknoir / E2E Budew"
    const saved = page.getByRole("link", { name: defaultName, exact: true })
    await expect(saved).toBeVisible()
    await page.reload()
    await saved.click()
    await expect(page.getByLabel("Deck name (optional)")).toHaveValue("")
    await expect(
      page.getByRole("button", { name: "Remove E2E Budew", exact: true })
    ).toBeVisible()

    const name = `League Deck ${randomUUID()}`
    await page.getByLabel("Deck name (optional)").fill(name)
    await page
      .getByRole("button", { name: "Remove E2E Budew", exact: true })
      .click()
    await page
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(page).toHaveURL(/\/decks$/)
    const deck = page
      .getByRole("listitem")
      .filter({ has: page.getByRole("link", { name, exact: true }) })
    await expect(deck).toContainText("E2E Dragapult ex / E2E Dusknoir")
    await expect(deck).not.toContainText("E2E Budew")
    await deck.getByRole("link", { name, exact: true }).click()
    await expect(page.getByLabel("Deck name (optional)")).toHaveValue(name)

    const editUrl = page.url()
    await page
      .getByRole("navigation", { name: "Breadcrumb" })
      .getByRole("link", { name: "Decks", exact: true })
      .click()
    const secondTab = await page.context().newPage()
    await secondTab.goto(editUrl)
    const revisedName = `${name} revised`
    await secondTab.getByLabel("Deck name (optional)").fill(revisedName)
    await secondTab
      .getByRole("button", { name: "Save changes", exact: true })
      .click()
    await expect(secondTab).toHaveURL(/\/decks$/)
    await secondTab.close()
    await page.getByRole("link", { name: "New Deck", exact: true }).click()
    await page.getByRole("link", { name: "Cancel", exact: true }).click()
    await page.getByRole("link", { name: revisedName, exact: true }).click()
    await expect(page.getByLabel("Deck name (optional)")).toHaveValue(
      revisedName
    )
  })
})
