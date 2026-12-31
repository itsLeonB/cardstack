import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { CreateEventBody } from "@/generated/endpoints/events/events.zod"
import { clerkAuth } from "@/lib/clerk-auth"
import { useEventSave } from "./use-event-save"

const original = {
  creationKey: "original-key",
  name: "League",
  date: "2026-06-01",
  deckId: "deck-1",
}
const corrected = {
  ...original,
  creationKey: "corrected-key",
  name: "Corrected Event",
}
const storageKey = "cardstack:event-save:v1:session-a:new-event"

function publishSession(id: string) {
  clerkAuth.publish({
    session: { id, getToken: async () => "token" },
    addListener: (listener) => {
      listener({ session: { id } })
      return () => {}
    },
    signOut: async () => {},
  })
}

function setup(
  request = vi.fn<
    (input: typeof original) => Promise<{ status: number; data: object }>
  >()
) {
  const onSaved = vi.fn()
  const hook = renderHook(() =>
    useEventSave({
      name: "new-event",
      schema: CreateEventBody,
      request,
      onSaved,
    })
  )
  return { ...hook, request, onSaved }
}

beforeEach(() => {
  sessionStorage.clear()
  publishSession("session-a")
})
afterEach(() => {
  vi.restoreAllMocks()
  clerkAuth.publish(null)
})

it("retries the exact attempted payload after an unknown response and a remount", async () => {
  const first = setup()
  first.request.mockRejectedValueOnce(new Error("Response lost"))
  await act(() => first.result.current.save(original))
  expect(first.result.current.locked).toBe(true)
  first.unmount()

  const retry = setup()
  retry.request.mockResolvedValueOnce({ status: 201, data: {} })
  expect(retry.result.current.restored).toEqual(original)
  await act(() => retry.result.current.save(corrected))
  expect(retry.request.mock.calls[0]?.[0]).toEqual(original)
  expect(retry.onSaved).toHaveBeenCalledOnce()
  expect(sessionStorage.getItem(storageKey)).toBeNull()
})

it("permits a new payload and key only after a confirmed input rejection", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({
    status: 400,
    data: {
      code: "match_input_rejected",
      detail: "Delete Game 3 before correcting this result.",
    },
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.error).toContain(
    "Delete Game 3 before correcting this result."
  )
  expect(hook.result.current.locked).toBe(false)
  expect(sessionStorage.getItem(storageKey)).toBeNull()
  hook.request.mockResolvedValueOnce({ status: 201, data: {} })
  await act(() => hook.result.current.save(corrected))
  expect(hook.request.mock.calls[1]?.[0]).toEqual(corrected)
  expect(hook.onSaved).toHaveBeenCalledOnce()
})

it.each(["session change", "unmount"])(
  "ignores a late save after %s without clearing recovery storage",
  async (change) => {
    let resolve!: (response: { status: number; data: object }) => void
    const request = vi.fn<
      (input: typeof original) => Promise<{ status: number; data: object }>
    >(
      () =>
        new Promise((done) => {
          resolve = done
        })
    )
    const hook = setup(request)
    let save!: Promise<void>
    act(() => {
      save = hook.result.current.save(original)
    })
    if (change === "session change") act(() => publishSession("session-b"))
    else hook.unmount()
    await act(async () => {
      resolve({ status: 201, data: {} })
      await save
    })
    expect(hook.onSaved).not.toHaveBeenCalled()
    expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(original)
  }
)

it.each(["read", "write"])(
  "sends nothing when storage %s fails",
  async (operation) => {
    vi.spyOn(
      Storage.prototype,
      operation === "read" ? "getItem" : "setItem"
    ).mockImplementation(() => {
      throw new Error("Storage unavailable")
    })
    const hook = setup()
    await act(() => hook.result.current.save(original))
    expect(hook.request).not.toHaveBeenCalled()
    expect(hook.result.current.error).toContain(
      operation === "read" ? "Could not read" : "Could not keep"
    )
  }
)

it("reports a confirmed save even if cleanup fails", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({ status: 201, data: {} })
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
    throw new Error("Storage unavailable")
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.locked).toBe(true)
  expect(hook.onSaved).toHaveBeenCalledWith(
    { status: 201, data: {} },
    expect.stringContaining("Saved, but")
  )
})

it("keeps a rejected payload locked if cleanup fails", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({
    status: 400,
    data: { code: "match_input_rejected" },
  })
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
    throw new Error("Storage unavailable")
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.locked).toBe(true)
  expect(hook.onSaved).not.toHaveBeenCalled()
})

it.each([404, 409])(
  "keeps a draft after HTTP %s until explicit discard",
  async (status) => {
    const first = setup()
    first.request.mockResolvedValueOnce({ status, data: {} })
    await act(() => first.result.current.save(original))
    expect(first.result.current.conflict).toBe(true)
    first.unmount()
    const reopened = setup()
    expect(reopened.result.current.restored).toEqual(original)
    const onDiscard = vi.fn()
    act(() => reopened.result.current.discard(onDiscard))
    expect(onDiscard).toHaveBeenCalledOnce()
    expect(sessionStorage.getItem(storageKey)).toBeNull()
  }
)

it("does not replace another pending save", async () => {
  const hook = setup()
  sessionStorage.setItem(storageKey, JSON.stringify(original))
  await act(() => hook.result.current.save(corrected))
  expect(hook.request).not.toHaveBeenCalled()
  expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(original)
})
