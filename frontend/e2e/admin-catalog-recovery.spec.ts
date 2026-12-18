import { clerk, setupClerkTestingToken } from "@clerk/testing/playwright"
import { expect, test } from "playwright/test"
import type { CatalogAttempt } from "../../admin/src/generated/models/catalogAttempt"
import type { CatalogRunView } from "../../admin/src/generated/models/catalogRunView"
import type { CatalogRunAdmission } from "../../admin/src/generated/models/catalogRunAdmission"
import type { CatalogRestartPreview } from "../../admin/src/generated/models/catalogRestartPreview"
import { SIGNED_IN_TAG, useSignedInSuite } from "./support/clerk-auth"
import { readClerkE2eCredentials } from "./support/clerk-credentials"

const adminURL = process.env.PLAYWRIGHT_ADMIN_BASE_URL

test.describe("Admin Catalog recovery", { tag: SIGNED_IN_TAG }, () => {
  useSignedInSuite()
  test.skip(!adminURL, "Set PLAYWRIGHT_ADMIN_BASE_URL to the built Admin app.")
  test.use({ baseURL: adminURL, storageState: { cookies: [], origins: [] } })

  test("inspects partial discovery, restarts, confirms recovery and reloads the earlier report", async ({
    page,
  }) => {
    const credentials = readClerkE2eCredentials(process.env)!
    const id = "00000000-0000-4000-8000-000000000014"
    const date = "2026-01-01T00:00:00Z"
    const failure = {
      source: "pokemon-asia",
      operation: "list-source-records",
      reason: "Source request failed.",
      severity: "retryable-error" as const,
      recordedAt: date,
      affectedCount: null,
      unit: "source records",
      impact: "Incomplete discovery blocks new Card creations.",
      action: "Check source access, then Restart.",
    }
    const outcomes = {
      version: 1,
      sourceCountsAvailable: true,
      missingImages: 0,
      missingSourceImages: 0,
      invalidSourceImages: 0,
      hostingOnly: 0,
      retryableErrors: 1,
      imageRepairs: 0,
      metadataTakeovers: 0,
      newCards: 0,
      skipped: 0,
      pendingReview: 0,
      sources: [
        {
          source: "pokemon-asia",
          status: "partially-failed",
          version: 1,
          expansionSets: 1,
          discoveredRecords: 2,
          listingSize: null,
          processed: 2,
          failed: 0,
          unchanged: 2,
          pendingReview: 0,
          newCards: 0,
          metadataChanges: 0,
          metadataTakeovers: 0,
          blockedCreations: 1,
          blockedReason: "Incomplete discovery blocks new Card creations.",
        },
      ],
    }
    const earlier: CatalogAttempt = {
      id: "00000000-0000-4000-8000-000000000001",
      number: 1,
      version: 1,
      complete: true,
      status: "partially-failed",
      summary: {
        stepStatuses: { "partially-failed": 1 },
        newCards: 0,
        updatedCards: 0,
        pendingReview: 0,
        imageRepairs: 0,
        warningGroups: 0,
        failureGroups: 1,
      },
      startedAt: date,
      updatedAt: date,
      finishedAt: date,
      steps: [
        {
          name: "ingest-asia",
          operation: "list-source-records",
          status: "partially-failed",
          startedAt: date,
          finishedAt: date,
          error: "",
          affectedCount: null,
          unit: "source records",
          outcomes,
          failures: [failure],
        },
      ],
    }
    const recovered: CatalogAttempt = {
      ...earlier,
      id: "00000000-0000-4000-8000-000000000002",
      number: 2,
      status: "completed",
      summary: {
        ...earlier.summary,
        stepStatuses: { completed: 1 },
        newCards: 1,
        failureGroups: 0,
      },
      steps: earlier.steps.map((step) => ({
        ...step,
        status: "completed",
        failures: [],
        outcomes: {
          ...outcomes,
          retryableErrors: 0,
          newCards: 1,
          sources: outcomes.sources.map((source) => ({
            ...source,
            status: "completed",
            listingSize: 3,
            blockedCreations: 0,
            blockedReason: "",
            newCards: 1,
          })),
        },
      })),
      recovery: {
        comparedTo: 1,
        recovered: [{ ...failure, step: "ingest-asia" }],
        recurring: [],
        new: [],
        unresolved: [],
      },
    }
    let restarted = false
    await page.route(
      /\/admin\/(check|catalog-runs)(?:[/?]|$)/,
      async (route) => {
        const request = route.request()
        const headers = {
          "access-control-allow-origin": request.headers().origin ?? "",
          "access-control-allow-headers": "authorization,content-type",
          "access-control-allow-methods": "GET,POST,OPTIONS",
        }
        if (request.method() === "OPTIONS")
          return route.fulfill({ status: 204, headers })
        // Check presence only: failed assertions must not print a session token.
        expect(Boolean(request.headers().authorization)).toBe(true)
        const url = new URL(request.url())
        if (url.pathname === "/admin/check")
          return route.fulfill({ status: 204, headers })
        const run = {
          id,
          state: restarted ? "success" : "failed",
          step: "ingest-asia",
          error: "",
          outcomes,
          attemptNumber: restarted ? 2 : 1,
          createdAt: date,
          updatedAt: date,
        }
        let data: CatalogRunView | CatalogRunAdmission | CatalogRestartPreview
        if (url.pathname.endsWith("/restart-preview")) {
          data = {
            token: "saved-checkpoint-preview",
            step: "ingest-asia",
            requiresConfirmation: false,
            retained: [],
            repeated: ["ingest-asia"],
            work: {
              sourceRecords: { unfinished: 1 },
              imageCards: 0,
              eligibleEmbeddings: 0,
              knownJobs: [],
              unknownSubmissions: [],
            },
          }
        } else if (url.pathname.endsWith("/retry")) {
          expect(request.postDataJSON().previewToken).toBe(
            "saved-checkpoint-preview"
          )
          restarted = true
          data = {
            admitted: true,
            run: {
              ...run,
              state: "success",
              attemptNumber: 2,
              attempt: recovered,
            },
          }
        } else {
          data = {
            active: null,
            selected: {
              ...run,
              attempt:
                restarted && url.searchParams.get("attempt") !== "1"
                  ? recovered
                  : earlier,
            },
            runs: [
              {
                id,
                state: run.state,
                attemptCount: restarted ? 2 : 1,
                createdAt: date,
              },
            ],
            attempts: (restarted ? [recovered, earlier] : [earlier]).map(
              ({ number, status, complete, startedAt }) => ({
                number,
                status,
                complete,
                startedAt,
              })
            ),
          }
        }
        return route.fulfill({ status: 200, headers, json: { data } })
      }
    )

    await setupClerkTestingToken({ page })
    await page.goto("/")
    await clerk.signIn({ page, emailAddress: credentials.email })
    await page.goto("/catalog-workflow")
    await expect(page.getByRole("heading", { name: "Attempt 1" })).toBeVisible()
    await expect(page.getByText("Blocked Card creations: 1")).toBeVisible()
    await page
      .getByRole("region", { name: "Failure details" })
      .locator("summary")
      .click()
    await expect(
      page.getByText(`Reason: ${failure.reason}`, { exact: true })
    ).toBeVisible()
    await page.getByRole("button", { name: "Restart", exact: true }).click()
    await page.getByRole("button", { name: "Start new attempt" }).click()
    await expect(page.getByRole("heading", { name: "Attempt 2" })).toBeVisible()
    await expect(page.getByText("Confirmed recoveries: 1")).toBeVisible()
    await page.reload()
    await expect(page.getByText("Confirmed recoveries: 1")).toBeVisible()
    await page.getByText("Previous attempts", { exact: true }).click()
    await page
      .getByRole("combobox", { name: "Saved attempt" })
      .selectOption("1")
    await page
      .getByRole("button", { name: "View attempt", exact: true })
      .click()
    await expect(page.getByRole("heading", { name: "Attempt 1" })).toBeVisible()
    await expect(page.getByText("Blocked Card creations: 1")).toBeVisible()
    await expect(page.getByText("Confirmed recoveries: 1")).toHaveCount(0)
  })
})
