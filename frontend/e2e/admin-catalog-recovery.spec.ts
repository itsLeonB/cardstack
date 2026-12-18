import { expect, test } from "playwright/test"
import type { CatalogRunView } from "../../admin/src/generated/models/catalogRunView"
import {
  SIGNED_IN_TAG,
  signInAsUser,
  useSignedInSuite,
} from "./support/clerk-auth"
import { readClerkE2eCredentials } from "./support/clerk-credentials"

const adminURL = process.env.PLAYWRIGHT_ADMIN_BASE_URL

test.describe("Admin Catalog recovery", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()
  test.skip(
    adminURL !== "http://admin:3001",
    "Requires the Compose fixture worker."
  )
  test.use({ baseURL: adminURL, storageState: { cookies: [], origins: [] } })

  test("inspects partial discovery, restarts, confirms recovery and reloads the earlier report", async ({
    page,
  }) => {
    test.setTimeout(60000)
    await signInAsUser(page, readClerkE2eCredentials(process.env)!.email)
    await page.goto("/catalog-workflow")
    await page.getByRole("button", { name: "Start", exact: true }).click()
    await expect(page).toHaveURL(/run=/)
    const run = new URL(page.url()).searchParams.get("run")
    const blocked = page.getByText("Blocked Card creations: 1", { exact: true })
    await expect(blocked).toBeVisible({ timeout: 15000 })
    const detail = page
      .getByRole("region", { name: "Failure details" })
      .locator("details")
      .filter({
        has: page.locator("summary", {
          hasText: "Pokémon Asia · fetch source detail",
        }),
      })
    await detail.locator("summary").click()
    await expect(
      detail.getByText("Reason: Operation failed.", { exact: true })
    ).toBeVisible()
    const identifier = detail.getByText(/^Identifiers: [0-9]+$/)
    await expect(identifier).toBeVisible()
    const failedID = (await identifier.innerText()).split(": ")[1]
    await page.getByRole("button", { name: "Restart", exact: true }).click()
    await expect(async () => {
      const retry = page.getByRole("button", {
        name: "Retry preview",
        exact: true,
      })
      if (await retry.isVisible()) await retry.click()
      await expect(
        page.getByRole("button", { name: "Start new attempt" })
      ).toBeVisible({ timeout: 1000 })
    }).toPass({ timeout: 15000 })
    await page.getByRole("button", { name: "Start new attempt" }).click()
    await expect(page.getByRole("heading", { name: "Attempt 2" })).toBeVisible()
    await expect(page.getByText("Confirmed recoveries: 1")).toBeVisible({
      timeout: 15000,
    })
    const saved = page.waitForResponse(
      (response) =>
        response.request().method() === "GET" &&
        new URL(response.url()).pathname === "/admin/catalog-runs" &&
        response.ok()
    )
    await page.reload()
    const { data }: { data: CatalogRunView } = await (await saved).json()
    expect(data.selected).toMatchObject({
      id: run,
      state: "success",
      attempt: {
        number: 2,
        complete: true,
        summary: { newCards: 2 },
        recovery: {
          comparedTo: 1,
          recovered: [
            {
              source: "pokemon-asia",
              operation: "fetch-source-detail",
              identifiers: [failedID],
            },
          ],
          unresolved: [],
        },
      },
    })
    await expect(page.getByText("Confirmed recoveries: 1")).toBeVisible()
    await page.getByText("Previous attempts", { exact: true }).click()
    await page
      .getByRole("combobox", { name: "Saved attempt" })
      .selectOption("1")
    await page
      .getByRole("button", { name: "View attempt", exact: true })
      .click()
    await expect(page.getByRole("heading", { name: "Attempt 1" })).toBeVisible()
    await page.reload()
    await expect(blocked).toBeVisible()
    await detail.locator("summary").click()
    await expect(
      detail.getByText("Identifiers: " + failedID, { exact: true })
    ).toBeVisible()
    await expect(page.getByText("Confirmed recoveries: 1")).toHaveCount(0)
  })
})
