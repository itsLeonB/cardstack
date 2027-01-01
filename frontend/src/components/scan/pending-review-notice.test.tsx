import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { PendingReviewNotice } from "./pending-review-notice"
import {
  savePageReview,
  loadPageReview,
  preparePageReviewConfirmation,
  resolvePageReviewConfirmation,
} from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import { useSession } from "@/lib/session"

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", () => ({ useSession: vi.fn() }))

const signedInAs = (id: string) =>
  vi.mocked(useSession).mockReturnValue({
    user: { id, name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  })

const reviewFor = (
  userId: string,
  collectionId: string,
  page: number
): PendingPageReview => ({
  userId,
  collectionId,
  page,
  grid: { rows: 1, columns: 1 },
  cells: [
    { photo: new Blob(["cell"]), match: { status: "failed" }, mark: "empty" },
  ],
})

function renderNotice(onJump = vi.fn()) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <PendingReviewNotice collectionId="col-1" onJump={onJump} />
    </QueryClientProvider>
  )
  return onJump
}

beforeEach(() => {
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("PendingReviewNotice", () => {
  const savingReview = () => ({
    ...reviewFor("user-1", "col-1", 7),
    reviewId: "review-7",
    confirmation: "saving" as const,
    confirmationAttemptId: "10000000-0000-4000-8000-000000000007",
  })

  it.each(["not-saved", "saved"] as const)(
    "checks the exact pending attempt without a Page GET before retirement: %s",
    async (outcome) => {
      signedInAs("user-1")
      const saved = savingReview()
      await savePageReview(saved)
      vi.stubGlobal(
        "fetch",
        vi.fn(async (_input, init) =>
          init?.method !== "POST"
            ? new Response(JSON.stringify({ detail: "Page missing" }), {
                status: 404,
              })
            : new Response(
                JSON.stringify({
                  data: {
                    outcome,
                    ...(outcome === "saved" && {
                      result: {
                        slots: [{ row: 1, column: 1, state: "empty" }],
                      },
                    }),
                  },
                }),
                { status: 200 }
              )
        )
      )
      const user = userEvent.setup()
      renderNotice()
      await user.click(
        await screen.findByRole("button", { name: "Retire Page 7 review" })
      )
      await user.click(
        await screen.findByRole("button", { name: "Check result and retire" })
      )
      await waitFor(async () =>
        expect((await loadPageReview(saved))?.confirmation).toBe(
          outcome === "saved" ? "confirmed" : undefined
        )
      )
      if (outcome === "not-saved") {
        expect(await loadPageReview(saved)).toBeUndefined()
        await waitFor(() =>
          expect(
            screen.queryByRole("group", { name: "Pending scans" })
          ).toBeNull()
        )
      } else {
        expect((await screen.findByRole("status")).textContent).toMatch(
          /Page was saved/
        )
        expect(screen.queryByRole("alert")).toBeNull()
        expect(await loadPageReview(saved)).toBeDefined()
        await user.click(
          await screen.findByRole("button", { name: "Clean up Page 7 review" })
        )
        await waitFor(async () =>
          expect(await loadPageReview(saved)).toBeUndefined()
        )
        await waitFor(() =>
          expect(
            screen.queryByRole("group", { name: "Pending scans" })
          ).toBeNull()
        )
      }
      expect(
        vi
          .mocked(fetch)
          .mock.calls.map(([input, init]) => [String(input), init?.method])
      ).toEqual([
        [
          expect.stringContaining(
            "/binder/pages/7/confirmations/10000000-0000-4000-8000-000000000007/resolve"
          ),
          "POST",
        ],
      ])
    }
  )

  it.each([undefined, "10000000-0000-4000-8000-000000000007"])(
    "cleans up an already confirmed review without loading its Page (attempt %s)",
    async (confirmationAttemptId) => {
      signedInAs("user-1")
      const saved = {
        ...savingReview(),
        confirmation: "confirmed" as const,
        confirmationAttemptId,
      }
      await savePageReview(saved)
      vi.stubGlobal(
        "fetch",
        vi.fn(async () => new Response("{}", { status: 404 }))
      )
      const user = userEvent.setup()
      renderNotice()
      await user.click(
        await screen.findByRole("button", { name: "Clean up Page 7 review" })
      )
      await waitFor(async () =>
        expect(await loadPageReview(saved)).toBeUndefined()
      )
      await waitFor(() =>
        expect(
          screen.queryByRole("group", { name: "Pending scans" })
        ).toBeNull()
      )
      expect(fetch).not.toHaveBeenCalled()
    }
  )

  it("keeps failed cleanup available for retry without another server request", async () => {
    signedInAs("user-1")
    const saved = { ...savingReview(), confirmation: "confirmed" as const }
    await savePageReview(saved)
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("{}", { status: 404 }))
    )
    const user = userEvent.setup()
    renderNotice()
    const button = await screen.findByRole("button", {
      name: "Clean up Page 7 review",
    })
    const remove = IDBObjectStore.prototype.delete
    const failure = vi
      .spyOn(IDBObjectStore.prototype, "delete")
      .mockImplementation(function (this: IDBObjectStore, key) {
        const request = remove.call(this, key)
        request.addEventListener("success", () => this.transaction.abort(), {
          once: true,
        })
        return request
      })
    try {
      await user.click(button)
      const alert = await screen.findByRole("alert")
      expect(alert.textContent).toMatch(/Could not clean up/)
      expect(alert.querySelector('svg[aria-hidden="true"]')).not.toBeNull()
      expect((await loadPageReview(saved))?.confirmation).toBe("confirmed")
      failure.mockRestore()
      await user.click(
        screen.getByRole("button", { name: "Clean up Page 7 review" })
      )
      await waitFor(async () =>
        expect(await loadPageReview(saved)).toBeUndefined()
      )
      expect(fetch).not.toHaveBeenCalled()
    } finally {
      failure.mockRestore()
    }
  })

  it("does not let an old list action retire a newer attempt", async () => {
    signedInAs("user-1")
    const saved = savingReview()
    await savePageReview(saved)
    vi.stubGlobal("fetch", vi.fn())
    const user = userEvent.setup()
    renderNotice()
    await user.click(
      await screen.findByRole("button", { name: "Retire Page 7 review" })
    )
    const editing = await resolvePageReviewConfirmation(saved, "not-saved")
    await preparePageReviewConfirmation(
      editing,
      "10000000-0000-4000-8000-000000000008"
    )
    const newer = await loadPageReview(saved)
    await user.click(
      await screen.findByRole("button", { name: "Check result and retire" })
    )
    expect((await screen.findByRole("alert")).textContent).toMatch(
      /moved|recovery/
    )
    expect(await loadPageReview(saved)).toEqual(newer)
    expect(fetch).not.toHaveBeenCalled()
  })

  it("keeps a legacy saving review without an attempt protected", async () => {
    signedInAs("user-1")
    await savePageReview({
      ...savingReview(),
      confirmationAttemptId: undefined,
    })
    renderNotice()
    await screen.findByRole("button", { name: "Go to Page 7" })
    expect(screen.queryByRole("button", { name: /Retire/ })).toBeNull()
  })

  it("shows nothing when this binder has no pending review", async () => {
    signedInAs("user-1")
    await savePageReview(reviewFor("user-1", "col-2", 3))
    renderNotice()

    // Let the list read finish before asserting that nothing is shown.
    await new Promise((resolve) => setTimeout(resolve, 10))
    expect(screen.queryByRole("group", { name: "Pending scans" })).toBeNull()
  })

  it("lists this binder's pending Pages in order, for the signed-in user only", async () => {
    signedInAs("user-1")
    await savePageReview(reviewFor("user-1", "col-1", 7))
    await savePageReview(reviewFor("user-1", "col-1", 4))
    await savePageReview(reviewFor("user-1", "col-2", 2))
    await savePageReview(reviewFor("user-2", "col-1", 3))
    renderNotice()

    const notice = await screen.findByRole("group", { name: "Pending scans" })
    expect(notice.textContent).toBe("Pages 4, 7 have a pending scan")
  })

  it("uses the singular for one pending Page", async () => {
    signedInAs("user-1")
    await savePageReview(reviewFor("user-1", "col-1", 4))
    renderNotice()

    const notice = await screen.findByRole("group", { name: "Pending scans" })
    expect(notice.textContent).toBe("Page 4 has a pending scan")
  })

  it("calls onJump with the Page whose number is pressed", async () => {
    const user = userEvent.setup()
    signedInAs("user-1")
    await savePageReview(reviewFor("user-1", "col-1", 4))
    await savePageReview(reviewFor("user-1", "col-1", 7))
    const onJump = renderNotice()

    await user.click(
      await screen.findByRole("button", { name: "Go to Page 7" })
    )
    expect(onJump).toHaveBeenCalledWith(7)
  })
})
