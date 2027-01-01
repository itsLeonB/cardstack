import { afterEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { ExpansionSetForm } from "./expansion-set-form"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const SERIES = {
  series: [
    {
      id: "series-sm",
      code: "matahari-bulan",
      name: "Matahari & Bulan",
      imageUrl: "",
      expansionSets: [
        {
          id: "set-sm1",
          code: "SM1",
          name: "Koleksi Matahari",
          releaseDate: "2016-12-02T00:00:00Z",
          imageUrl: "",
        },
      ],
    },
  ],
  ungroupedExpansionSets: [
    {
      id: "set-loose",
      code: "LOOSE",
      name: "Set tanpa Series",
      releaseDate: "2020-01-01T00:00:00Z",
      imageUrl: "",
    },
  ],
}

interface Write {
  method: string
  path: string
  body: unknown
}

/**
 * Stubs the API: GET /catalog/series, POST /admin/expansion-sets and PUT
 * /admin/expansion-sets/{id}. `writes` records the two writes.
 */
function renderForm(writeResponse?: () => Response, failSeries = false) {
  const writes: Write[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname
      const method = init?.method ?? "GET"
      if (method === "POST" || method === "PUT") {
        writes.push({ method, path, body: JSON.parse(String(init?.body)) })
        return writeResponse
          ? writeResponse()
          : savedResponse(method === "POST" ? 201 : 200)
      }
      if (path === "/admin/card-source-records") return json({ data: [] })
      if (path === "/admin/card-match-reviews")
        return Response.json({
          data: [],
          meta: {
            total: 0,
            page: 1,
            limit: 20,
            pending: 0,
            pendingAll: 0,
            expansionSets: [],
            saved: 0,
            reasons: [],
          },
        })
      if (failSeries) {
        failSeries = false
        throw new TypeError("internal")
      }
      return json({ data: SERIES })
    })
  )
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <ExpansionSetForm />
    </QueryClientProvider>
  )
  return writes
}

interface StubBody {
  data?: object
  status?: number
  title?: string
  detail?: string
}

function json(body: StubBody, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  })
}

function savedResponse(status: number) {
  return json({ data: { id: "x", code: "x", name: "x", imageUrl: "" } }, status)
}

function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

async function chooseSeries(name: string) {
  const series = await screen.findByLabelText("Series")
  await screen.findByRole("option", { name })
  fireEvent.change(series, {
    target: {
      value: screen.getByRole("option", { name }).getAttribute("value") ?? "",
    },
  })
}

it("retries a failed Series read", async () => {
  renderForm(undefined, true)
  expect((await screen.findByRole("alert")).textContent).toMatch(
    /Could not load Series/
  )
  fireEvent.click(screen.getByRole("button", { name: /Retry/ }))
  await screen.findByRole("option", { name: "Matahari & Bulan" })
})

function save() {
  fireEvent.click(screen.getByRole("button", { name: "Save set" }))
}

describe("ExpansionSetForm", () => {
  it("shows linked errors on blur and clears them while correcting", async () => {
    renderForm()
    const name = screen.getByLabelText("Name")
    expect(screen.queryByRole("alert")).toBeNull()
    fill("Name", "   ")
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.blur(name)
    await screen.findByText("Name is required.")
    const error = screen.getByRole("alert")
    expect(name.getAttribute("aria-invalid")).toBe("true")
    expect(name.getAttribute("aria-describedby")).toBe(error.id)
    fill("Name", "Promo")
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(name.getAttribute("aria-invalid")).toBe("false")
  })

  it("checks untouched fields on submit, focuses the first error and accepts corrections", async () => {
    const writes = renderForm()
    save()
    for (const message of [
      "Code is required.",
      "Name is required.",
      "Release date is required.",
      "Series is required.",
    ]) {
      await screen.findByText(message)
    }
    await waitFor(() =>
      expect(document.activeElement).toBe(screen.getByLabelText("Code"))
    )
    expect(writes).toEqual([])
    fill("Code", "SM-P")
    fill("Name", "  Promo  ")
    fill("Release date", "2019-05-08")
    await chooseSeries("Matahari & Bulan")
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    save()
    await screen.findByText("Saved SM-P.")
    expect(writes).toEqual([
      {
        method: "POST",
        path: "/admin/expansion-sets",
        body: {
          code: "SM-P",
          name: "Promo",
          releaseDate: "2019-05-08",
          seriesId: "series-sm",
        },
      },
    ])
  })

  it.each(["new", "existing"])(
    "enforces generated name length for a %s set",
    async (mode) => {
      const writes = renderForm()
      await chooseSeries("Matahari & Bulan")
      if (mode === "existing") {
        fireEvent.change(screen.getByLabelText("Existing set"), {
          target: { value: "set-sm1" },
        })
      } else {
        fill("Code", "SM-P")
        fill("Release date", "2019-05-08")
      }
      fill("Name", "x".repeat(201))
      fireEvent.blur(screen.getByLabelText("Name"))
      await screen.findByRole("alert")
      save()
      await waitFor(() =>
        expect(screen.getByLabelText("Name").getAttribute("aria-invalid")).toBe(
          "true"
        )
      )
      expect(writes).toEqual([])
      fill("Name", "x".repeat(200))
      await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
      save()
      await screen.findByText(
        mode === "existing" ? "Saved SM1." : "Saved SM-P."
      )
      expect(writes).toHaveLength(1)
    }
  )

  it.each(["rejection", "network"])(
    "retains the draft after %s and saves a corrected retry",
    async (failure) => {
      let attempts = 0
      const writes = renderForm(() => {
        attempts++
        if (attempts > 1) return savedResponse(201)
        if (failure === "network") throw new TypeError("Failed to fetch")
        return json({ detail: "Code already exists" }, 409)
      })
      await chooseSeries("Matahari & Bulan")
      fill("Code", "SM1")
      fill("Name", "Promo")
      fill("Release date", "2019-05-08")
      save()
      await screen.findByRole("alert")
      expect(screen.getByLabelText("Name")).toHaveProperty("value", "Promo")
      expect(screen.getByLabelText("Release date")).toHaveProperty(
        "value",
        "2019-05-08"
      )
      expect(screen.queryByRole("status")).toBeNull()
      fill("Code", "SM-P")
      save()
      await screen.findByText("Saved SM-P.")
      expect(screen.queryByRole("alert")).toBeNull()
      expect(writes).toEqual([
        {
          method: "POST",
          path: "/admin/expansion-sets",
          body: {
            code: "SM1",
            name: "Promo",
            releaseDate: "2019-05-08",
            seriesId: "series-sm",
          },
        },
        {
          method: "POST",
          path: "/admin/expansion-sets",
          body: {
            code: "SM-P",
            name: "Promo",
            releaseDate: "2019-05-08",
            seriesId: "series-sm",
          },
        },
      ])
    }
  )

  it("clears validation when switching records and returns to new-set creation", async () => {
    const writes = renderForm()
    await screen.findByRole("option", { name: /LOOSE/ })
    save()
    await screen.findByText("Name is required.")
    fireEvent.change(screen.getByLabelText("Existing set"), {
      target: { value: "set-loose" },
    })
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.getByLabelText("Name")).toHaveProperty(
      "value",
      "Set tanpa Series"
    )
    fireEvent.change(screen.getByLabelText("Existing set"), {
      target: { value: "" },
    })
    expect(screen.getByLabelText("Name")).toHaveProperty("value", "")
    expect(screen.getByLabelText("Code").hasAttribute("readonly")).toBe(false)
    expect(writes).toEqual([])
  })

  it("creates a set under a chosen Series", async () => {
    const puts = renderForm()

    fill("Code", "SM-P")
    fill("Name", "Kartu Promo Matahari & Bulan")
    fill("Release date", "2019-05-08")
    await chooseSeries("Matahari & Bulan")
    save()

    await screen.findByText("Saved SM-P.")
    expect(puts).toEqual([
      {
        method: "POST",
        path: "/admin/expansion-sets",
        body: {
          code: "SM-P",
          name: "Kartu Promo Matahari & Bulan",
          releaseDate: "2019-05-08",
          seriesId: "series-sm",
        },
      },
    ])
  })

  it("edits an existing set: loads its fields, keeps its code, PUTs every field by id", async () => {
    const puts = renderForm()

    await screen.findByRole("option", { name: /SM1/ })
    fireEvent.change(screen.getByLabelText("Existing set"), {
      target: { value: "set-sm1" },
    })

    expect(screen.getByLabelText("Code")).toHaveProperty("value", "SM1")
    expect(screen.getByLabelText("Code").hasAttribute("readonly")).toBe(true)
    expect(screen.getByLabelText("Name")).toHaveProperty(
      "value",
      "Koleksi Matahari"
    )
    expect(screen.getByLabelText("Release date")).toHaveProperty(
      "value",
      "2016-12-02"
    )

    fill("Name", "Koleksi Matahari (diperbaiki)")
    save()

    await screen.findByText("Saved SM1.")
    expect(puts).toEqual([
      {
        method: "PUT",
        path: "/admin/expansion-sets/set-sm1",
        body: {
          name: "Koleksi Matahari (diperbaiki)",
          releaseDate: "2016-12-02",
          seriesId: "series-sm",
        },
      },
    ])
  })

  it("lists a set with no Series and requires a Series before the PUT", async () => {
    const puts = renderForm()

    await screen.findByRole("option", { name: /LOOSE/ })
    fireEvent.change(screen.getByLabelText("Existing set"), {
      target: { value: "set-loose" },
    })
    expect(screen.getByLabelText("Name")).toHaveProperty(
      "value",
      "Set tanpa Series"
    )

    save()
    await screen.findByText("Series is required.")
    expect(puts).toEqual([])

    await chooseSeries("Matahari & Bulan")
    save()

    await screen.findByText("Saved LOOSE.")
    expect(puts).toEqual([
      {
        method: "PUT",
        path: "/admin/expansion-sets/set-loose",
        body: {
          name: "Set tanpa Series",
          releaseDate: "2020-01-01",
          seriesId: "series-sm",
        },
      },
    ])
  })

  it("sends nothing when a field is missing", async () => {
    const puts = renderForm()
    await chooseSeries("Matahari & Bulan")

    fill("Code", "SM-P")
    save()

    await screen.findByText("Name is required.")
    expect(puts).toEqual([])
  })

  it("sends nothing for a code the API would refuse", async () => {
    const puts = renderForm()
    await chooseSeries("Matahari & Bulan")

    fill("Code", "SM P/1")
    fill("Name", "Promo")
    fill("Release date", "2019-05-08")
    save()

    await screen.findByText(/Code may contain only/)
    expect(puts).toEqual([])
  })

  it("shows the API's refusal inline", async () => {
    renderForm(() =>
      json(
        {
          status: 422,
          title: "Unprocessable Entity",
          detail: "series not found",
        },
        422
      )
    )
    await chooseSeries("Matahari & Bulan")

    fill("Code", "SM-P")
    fill("Name", "Promo")
    fill("Release date", "2019-05-08")
    save()

    const alert = await screen.findByRole("alert")
    expect(alert.textContent).toContain("series not found")
    expect(screen.queryByText("Saved SM-P.")).toBeNull()
  })

  it("shows a duplicate code as the API's conflict, not as an update", async () => {
    const writes = renderForm(() =>
      json(
        {
          status: 409,
          title: "Conflict",
          detail: "an expansion set with this code already exists",
        },
        409
      )
    )
    await chooseSeries("Matahari & Bulan")

    fill("Code", "SM1")
    fill("Name", "Promo")
    fill("Release date", "2019-05-08")
    save()

    const alert = await screen.findByRole("alert")
    expect(alert.textContent).toContain("already exists")
    expect(writes.map((w) => w.method)).toEqual(["POST"])
  })
})
