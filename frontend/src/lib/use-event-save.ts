import { useEffect, useRef, useState } from "react"
import { z } from "zod"
import { clerkAuth } from "@/lib/clerk-auth"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"

// Persist before sending: a lost response must not turn a retry into a new record.
export function useEventSave<T, R extends { status: number; data: unknown }>({
  name,
  schema,
  request,
  onSaved,
}: {
  name: string
  schema: z.ZodType<T>
  request: (input: T) => Promise<R>
  onSaved: (
    data: Extract<R["data"], { data: object }>["data"],
    warning: string
  ) => void
}) {
  const version = useDeckSessionVersion()
  const sessionId = clerkAuth.currentSessionId()
  const storageKey = sessionId
    ? `cardstack:event-save:v1:${sessionId}:${name}`
    : null
  const [restored] = useState(() => {
    try {
      const raw = storageKey ? sessionStorage.getItem(storageKey) : null
      return {
        input: raw ? schema.parse(JSON.parse(raw)) : null,
        failed: false,
      }
    } catch {
      return { input: null, failed: true }
    }
  })
  const [attempt, setAttempt] = useState<T | null>(restored.input)
  const [error, setError] = useState(
    restored.failed
      ? "Could not read the pending save. Restore browser storage and reload before saving."
      : ""
  )
  const [busy, setBusy] = useState(false)
  const [conflict, setConflict] = useState(false)
  const sending = useRef(false)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const active = () =>
    mounted.current && version === clerkAuth.currentSessionVersion()

  function removeAttempt(input: T) {
    if (!storageKey) throw new Error("No session")
    if (sessionStorage.getItem(storageKey) === JSON.stringify(input)) {
      sessionStorage.removeItem(storageKey)
    }
  }

  async function save(input: T) {
    if (sending.current || restored.failed || conflict || !active()) return
    const checked = schema.safeParse(attempt ?? input)
    if (!checked.success) {
      setError("Check the form details before saving.")
      return
    }
    const payload = checked.data
    try {
      if (!storageKey) throw new Error("No session")
      const raw = sessionStorage.getItem(storageKey)
      if (raw && raw !== JSON.stringify(payload)) {
        setError(
          "Another pending save exists. Reload to recover it before saving."
        )
        return
      }
      sessionStorage.setItem(storageKey, JSON.stringify(payload))
    } catch {
      setError(
        "Could not keep a safe retry. Enable browser storage before saving."
      )
      return
    }
    setAttempt(payload)
    setError("")
    setBusy(true)
    sending.current = true
    try {
      const response = await readInSession(
        version,
        clerkAuth.currentSessionVersion,
        () => request(payload)
      )
      if (!active()) return
      if (
        (response.status === 200 || response.status === 201) &&
        hasSaveData<R["data"]>(response.data)
      ) {
        let warning = ""
        try {
          removeAttempt(payload)
          setAttempt(null)
        } catch {
          warning =
            "Saved, but browser storage cleanup failed. Enable storage before recording another game."
        }
        onSaved(response.data.data, warning)
      } else if (
        response.status === 400 &&
        z
          .object({ code: z.literal("match_input_rejected") })
          .safeParse(response.data).success
      ) {
        try {
          removeAttempt(payload)
          setAttempt(null)
          const rejected = z
            .object({ detail: z.string() })
            .safeParse(response.data)
          setError(
            `${rejected.success ? rejected.data.detail : "The details were rejected."} Correct them and save again.`
          )
        } catch {
          setError(
            "The details were rejected, but the retry could not be cleared. Restore browser storage and retry before correcting them."
          )
        }
      } else if (response.status === 404 || response.status === 409) {
        setConflict(true)
        setError(
          "This record changed elsewhere. Your draft is kept. Return to Events to view the saved record, or discard this draft."
        )
      } else {
        setError(
          "Save was not confirmed. Details are locked for a safe retry. Select Retry save."
        )
      }
    } catch {
      if (active())
        setError(
          "Save was not confirmed. Details are locked for a safe retry. Select Retry save."
        )
    } finally {
      sending.current = false
      if (active()) setBusy(false)
    }
  }

  async function retry() {
    if (attempt !== null) await save(attempt)
  }

  function discard(onDiscard: () => void) {
    if (!active() || busy) return
    try {
      if (!storageKey) throw new Error("No session")
      const raw = sessionStorage.getItem(storageKey)
      if (raw && (!attempt || raw !== JSON.stringify(attempt))) {
        setError("The pending save changed. Reload before discarding it.")
        return
      }
      sessionStorage.removeItem(storageKey)
      onDiscard()
    } catch {
      setError(
        "Could not discard the draft. Restore browser storage and try again."
      )
    }
  }

  return {
    restored: restored.input,
    blocked: restored.failed,
    locked: attempt !== null,
    busy,
    conflict,
    error,
    save,
    retry,
    discard,
  }
}

function hasSaveData<T>(data: T): data is Extract<T, { data: object }> {
  return z.object({ data: z.record(z.string(), z.unknown()) }).safeParse(data)
    .success
}
