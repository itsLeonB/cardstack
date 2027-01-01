import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { MAX_IMAGE_BYTES } from "@/lib/admin-card-upload"
import { CardForm } from "./card-form"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

// jsdom decodes no images and makes no object URLs, so the browser's decoder
// reports `size`, and previews are fake addresses.
let decoded = { width: 720, height: 1005 }
beforeEach(() => {
  decoded = { width: 720, height: 1005 }
  vi.stubGlobal(
    "createImageBitmap",
    vi.fn(async () => ({ ...decoded, close: () => {} }))
  )
  URL.createObjectURL = vi.fn(() => "blob:preview")
  URL.revokeObjectURL = vi.fn()
})

const SIGNED_URL = "https://bucket.test/cards/c1?sig=1"

interface Call {
  method: string
  path: string
  body: unknown
}

function json<T>(status: number, body: T) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  })
}

interface Stub {
  failOptions?: string
  /** The lookup of the Card at a collector number; defaults to "no such card". */
  lookup?: (localId: string, cardId: string) => Response | Promise<Response>
  create?: () => Response | Promise<Response>
  update?: () => Response
  confirm?: () => Response | Promise<Response>
}

const missing = () => json(404, { status: 404, detail: "card not found" })

/** A Card ingestion wrote: a Trainer with a tag, a rarity and an illustrator. */
const stored = () =>
  json(200, {
    data: {
      id: "c9",
      expansionSetId: "set-1",
      localId: "002",
      name: "Typo",
      category: "Trainer",
      tags: ["Supporter"],
      rarityId: "r-2",
      illustrator: "Arita",
      imageUrl: "https://img.test/c9",
    },
  })

/** The API as the form meets it: lookups, the create and update, the upload calls. */
function stubApi({ lookup, create, update, confirm, failOptions }: Stub = {}) {
  const calls: Call[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const path = url === SIGNED_URL ? "bucket" : new URL(url).pathname
      const method = init?.method ?? "GET"
      if (method !== "GET" || path === "/admin/cards") {
        calls.push({ method, path, body: init?.body })
      }

      if (path === failOptions) {
        failOptions = undefined
        return json(503, { detail: "internal" })
      }
      if (path === "/catalog/series") {
        return json(200, {
          data: {
            series: [],
            ungroupedExpansionSets: [
              { id: "set-1", code: "SM-P", name: "Kartu Promo", imageUrl: "" },
            ],
          },
        })
      }
      if (path === "/admin/card-source-records") return json(200, { data: [] })
      if (path === "/catalog/rarities") {
        return json(200, {
          data: [{ id: "r-2", code: "RR", name: "Double Rare" }],
        })
      }
      if (path === "/admin/cards" && method === "GET") {
        const localId = new URL(url).searchParams.get("localId") ?? ""
        return lookup
          ? lookup(localId, new URL(url).searchParams.get("cardId") ?? "")
          : missing()
      }
      if (path === "/admin/cards") {
        return create ? create() : json(201, { data: { id: "c1" } })
      }
      if (method === "PUT" && path.startsWith("/admin/cards/")) {
        return update ? update() : json(200, { data: { id: "c9" } })
      }
      if (path.endsWith("/image-upload")) {
        return json(200, {
          data: { url: SIGNED_URL, contentType: "image/png", expiresAt: "x" },
        })
      }
      if (path === "bucket") return new Response(null, { status: 200 })
      return confirm ? confirm() : json(200, { data: { id: "c1" } })
    })
  )
  return calls
}

/** Everything the form sent that changes something: no lookups. */
const writes = (calls: Call[]) => calls.filter((c) => c.method !== "GET")

function mountForm() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <CardForm />
    </QueryClientProvider>
  )
  return queryClient
}

it.each([
  ["series", "Expansion Sets", /SM-P/],
  ["rarities", "rarities", /Double Rare/],
] as const)(
  "retries failed %s choices without clearing the draft",
  async (path, label, option) => {
    stubApi({ failOptions: "/catalog/" + path })
    mountForm()
    const input = screen.getByLabelText<HTMLInputElement>("Collector number")
    fireEvent.change(input, { target: { value: "009" } })
    expect((await screen.findByRole("alert")).textContent).toMatch(
      "Could not load " + label
    )
    fireEvent.click(screen.getByRole("button", { name: /Retry/ }))
    await screen.findByRole("option", { name: option })
    expect(input.value).toBe("009")
  }
)

async function renderForm() {
  const client = mountForm()
  await screen.findByRole("option", { name: /SM-P/ })
  await screen.findByRole("option", { name: "Double Rare" })
  return client
}

function fill(fields: Record<string, string>) {
  for (const [label, value] of Object.entries(fields)) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } })
  }
}

const NEW_CARD = /New card\./
const EXISTING_CARD = /Editing the existing card SM-P/

/** Enters the set and number, and waits until the lookup has answered. */
async function enter(localId: string, answer: RegExp = NEW_CARD) {
  fill({ "Expansion set": "set-1", "Collector number": localId })
  await screen.findByText(answer)
}

const value = (label: string) =>
  screen.getByLabelText<HTMLInputElement>(label).value

const pickImage = (file = new File(["x"], "card.png", { type: "image/png" })) =>
  fireEvent.change(screen.getByLabelText("Image"), {
    target: { files: [file] },
  })

/** Picks an image the checks accept and waits for its preview. */
async function chooseImage(file?: File) {
  pickImage(file)
  await screen.findByRole("img", { name: "Preview of the chosen image" })
}

const save = () => fireEvent.click(screen.getByRole("button", { name: "Save" }))
const upload = () =>
  fireEvent.click(screen.getByRole("button", { name: "Upload image" }))

const created = (imageUrl?: string) =>
  json(201, { data: { id: "c1", imageUrl } })

describe("CardForm details, a new card", () => {
  it("validates the name on blur and clears its linked error during correction", async () => {
    const calls = stubApi()
    await renderForm()
    const name = screen.getByLabelText("Name")
    fireEvent.change(name, { target: { value: "   " } })
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.blur(name)
    const error = await screen.findByRole("alert")
    expect(error.textContent).toMatch(/Name is required/)
    expect(error.querySelector("svg")).not.toBeNull()
    expect(name.getAttribute("aria-invalid")).toBe("true")
    expect(name.getAttribute("aria-describedby")).toBe(error.id)
    fireEvent.change(name, { target: { value: "Pikachu" } })
    await vi.waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(name.getAttribute("aria-invalid")).toBe("false")
    fireEvent.change(name, { target: { value: "x".repeat(201) } })
    expect((await screen.findByRole("alert")).textContent).toMatch(/200/)
    fireEvent.change(name, { target: { value: "Pikachu" } })
    await vi.waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(writes(calls)).toEqual([])
  })
  it("creates a card without an image and says it stays hidden", async () => {
    const calls = stubApi({ create: () => created() })
    await renderForm()

    await enter("002")
    fill({
      Name: "Professor's Research",
      Type: "Supporter",
      Rarity: "r-2",
    })
    save()

    expect((await screen.findByRole("status")).textContent).toMatch(
      /Saved SM-P 002.*hidden from the catalog until an image is uploaded/
    )
    expect(writes(calls).map((c) => [c.method, c.path])).toEqual([
      ["POST", "/admin/cards"],
    ])
    expect(JSON.parse(String(writes(calls)[0].body))).toEqual({
      expansionSetId: "set-1",
      localId: "002",
      name: "Professor's Research",
      category: "Trainer",
      tags: ["Supporter"],
      rarityId: "r-2",
    })
  })

  it("does not call a card hidden once it has an image", async () => {
    stubApi({ create: () => created("https://img.test/c1") })
    await renderForm()

    await enter("002")
    fill({ Name: "Fixed name" })
    save()

    const status = await screen.findByRole("status")
    expect(status.textContent).toMatch(/Saved SM-P 002/)
    expect(status.textContent).not.toMatch(/hidden/)
  })

  it("leaves the tags and rarity out for a Pokémon on the default rarity", async () => {
    const calls = stubApi()
    await renderForm()

    await enter("003")
    fill({ Name: "Pikachu" })
    save()

    await screen.findByText(/Saved SM-P 003/)
    expect(JSON.parse(String(writes(calls)[0].body))).toEqual({
      expansionSetId: "set-1",
      localId: "003",
      name: "Pikachu",
      category: "Pokémon",
    })
  })

  it("asks for a set, a number and a name before sending anything", async () => {
    const calls = stubApi()
    await renderForm()

    save()

    const errors = await screen.findAllByRole("alert")
    expect(errors.map((error) => error.textContent).join(" ")).toMatch(/name/i)
    expect(document.activeElement).toBe(screen.getByLabelText("Expansion set"))
    expect(
      screen.getByLabelText("Collector number").getAttribute("aria-invalid")
    ).toBe("true")
    expect(screen.getByLabelText("Name").getAttribute("aria-invalid")).toBe(
      "true"
    )
    expect(calls).toEqual([])
  })

  it("shows the API's conflict when the number turns out to exist", async () => {
    const calls = stubApi({
      create: () =>
        json(409, { status: 409, detail: "a card with this number exists" }),
    })
    await renderForm()

    await enter("002")
    fill({ Name: "Pikachu" })
    save()

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /number exists/
    )
    expect(writes(calls).map((c) => c.method)).toEqual(["POST"])
  })

  it("saves and moves to the next number in the same set", async () => {
    const calls = stubApi()
    await renderForm()

    await enter("009")
    fill({ Name: "Pikachu" })
    fireEvent.click(screen.getByRole("button", { name: "Save and next" }))

    await screen.findByText(/Saved SM-P 009/)
    expect(writes(calls).map((c) => c.path)).toEqual(["/admin/cards"])
    expect(
      screen.getByLabelText<HTMLSelectElement>("Expansion set").value
    ).toBe("set-1")
    expect(value("Collector number")).toBe("010")
    expect(value("Name")).toBe("")
  })

  it("carries the number past its padding", async () => {
    stubApi()
    await renderForm()

    await enter("99")
    fill({ Name: "Pikachu" })
    fireEvent.click(screen.getByRole("button", { name: "Save and next" }))

    await screen.findByText(/Saved SM-P 99/)
    expect(value("Collector number")).toBe("100")
  })

  it("keeps the form as it is when a save and next fails", async () => {
    stubApi({
      create: () => json(422, { status: 422, detail: "bad rarity" }),
    })
    await renderForm()

    await enter("009")
    fill({ Name: "Pikachu" })
    fireEvent.click(screen.getByRole("button", { name: "Save and next" }))

    expect((await screen.findByRole("alert")).textContent).toMatch(/bad rarity/)
    expect(value("Collector number")).toBe("009")
    expect(value("Name")).toBe("Pikachu")
  })

  it.each(["success", "network failure"])(
    "keeps edits made after Save while loading default rarity: %s",
    async (outcome) => {
      let finish!: (response: Response) => void
      let fail!: (reason: Error) => void
      const reply = new Promise<Response>((resolve, reject) => {
        finish = resolve
        fail = reject
      })
      const calls = stubApi({
        create: () => json(201, { data: { id: "c9" } }),
        lookup: vi
          .fn<() => Response | Promise<Response>>(stored)
          .mockImplementationOnce(missing)
          .mockImplementationOnce(() => reply),
      })
      await renderForm()
      await enter("009")
      fill({ Name: "Pikachu" })
      save()
      await screen.findByText(/Saved SM-P 009/)
      await screen.findByText(/Checking for an existing card/)
      fill({ Name: "Raichu" })
      await chooseImage()
      if (outcome === "network failure") {
        fail(new TypeError("Failed to fetch"))
        const retry = await screen.findByRole("button", {
          name: "Retry lookup",
        })
        expect(screen.getByRole("button", { name: "Save" })).toHaveProperty(
          "disabled",
          true
        )
        save()
        fireEvent.click(retry)
      } else finish(stored())
      await screen.findByText(EXISTING_CARD)
      expect(value("Name")).toBe("Raichu")
      expect(value("Rarity")).toBe("r-2")
      expect(screen.getByRole("img", { name: /Preview/ })).not.toBeNull()
      save()
      await vi.waitFor(() =>
        expect(writes(calls).map(({ method, path }) => [method, path])).toEqual(
          [
            ["POST", "/admin/cards"],
            ["PUT", "/admin/cards/c9"],
          ]
        )
      )
    }
  )

  it.each(["009", "025"])(
    "keeps edits and a replacement photo for %s made while Save and next is pending",
    async (number) => {
      let finishReply!: (value: Response) => void
      const reply = new Promise<Response>((resolve) => {
        finishReply = resolve
      })
      let saved = false
      const calls = stubApi({
        create: () => reply,
        lookup: (localId) =>
          saved && localId === "009" ? stored() : missing(),
      })
      await renderForm()
      await enter("009")
      fill({ Name: "Pikachu" })
      fireEvent.click(screen.getByRole("button", { name: "Save and next" }))
      await vi.waitFor(() => expect(writes(calls)).toHaveLength(1))
      fill({ "Collector number": number, Name: "Raichu" })
      await chooseImage()
      saved = true
      finishReply(json(201, { data: { id: "c9" } }))
      await screen.findByText(/Saved SM-P 009/)
      if (number === "009") await screen.findByText(EXISTING_CARD)
      expect(value("Collector number")).toBe(number)
      expect(value("Name")).toBe("Raichu")
      expect(screen.getByRole("img", { name: /Preview/ })).not.toBeNull()
    }
  )

  it("forgets the chosen image when it moves to the next number", async () => {
    stubApi()
    await renderForm()

    await enter("009")
    fill({ Name: "Pikachu" })
    await chooseImage()
    fireEvent.click(screen.getByRole("button", { name: "Save and next" }))

    await screen.findByText(/Saved SM-P 009/)
    expect(screen.queryByRole("img")).toBeNull()
    upload()
    expect((await screen.findByRole("alert")).textContent).toMatch(
      /Choose an image file/
    )
  })

  it("does not create from a cached 404 after a failed refetch", async () => {
    const calls = stubApi({
      lookup: vi
        .fn<() => Promise<Response>>()
        .mockResolvedValueOnce(missing())
        .mockRejectedValue(new Error("offline")),
    })
    const client = await renderForm()
    await enter("002")
    fill({ Name: "Draft" })
    await client.refetchQueries()
    await screen.findByRole("button", { name: "Retry lookup" })
    expect(screen.queryByText(NEW_CARD)).toBeNull()
    save()
    expect(writes(calls)).toEqual([])
  })

  it("sends nothing while the lookup cannot say whether the card exists", async () => {
    let finish!: (response: Response) => void
    const reply = new Promise<Response>((resolve) => {
      finish = resolve
    })
    const calls = stubApi({
      lookup: vi
        .fn<() => Response | Promise<Response>>(missing)
        .mockImplementationOnce(() => reply),
    })
    await renderForm()

    fill({ "Expansion set": "set-1", "Collector number": "002", Name: "X" })
    await screen.findByText(/Checking for an existing card/)
    save()
    expect(screen.getByRole("button", { name: "Save" })).toHaveProperty(
      "disabled",
      true
    )
    finish(json(500, { status: 500 }))
    await screen.findByText(/Could not check whether this card exists\./)
    save()

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /Could not check/
    )
    fireEvent.click(screen.getByRole("button", { name: /Retry/ }))
    await screen.findByText(/New card./)
    expect(value("Name")).toBe("X")
    expect(screen.queryByRole("alert")).toBeNull()
    expect(writes(calls)).toEqual([])
  })
})

describe("CardForm details, an existing card", () => {
  it("loads every field of the card the set and number name", async () => {
    stubApi({ lookup: stored })
    await renderForm()

    await enter("002", EXISTING_CARD)

    expect(value("Name")).toBe("Typo")
    expect(value("Type")).toBe("Supporter")
    expect(value("Rarity")).toBe("r-2")
    expect(value("Illustrator")).toBe("Arita")
  })

  it("replaces the card by id with every field of the form, not only the changed one", async () => {
    const calls = stubApi({
      lookup: stored,
      update: () =>
        json(200, { data: { id: "c9", imageUrl: "https://img.test/c9" } }),
    })
    await renderForm()
    await enter("002", EXISTING_CARD)

    fill({ Name: "Fixed" })
    save()

    const status = await screen.findByRole("status")
    expect(status.textContent).toMatch(/Saved SM-P 002/)
    expect(status.textContent).not.toMatch(/hidden/)
    expect(writes(calls).map((c) => [c.method, c.path])).toEqual([
      ["PUT", "/admin/cards/c9"],
    ])
    expect(JSON.parse(String(writes(calls)[0].body))).toEqual({
      name: "Fixed",
      category: "Trainer",
      tags: ["Supporter"],
      rarityId: "r-2",
      illustrator: "Arita",
    })
  })

  it("keeps an unsaved print and photo through a failed refetch and Retry", async () => {
    const calls = stubApi({
      lookup: vi
        .fn<() => Promise<Response>>()
        .mockResolvedValueOnce(stored())
        .mockRejectedValueOnce(new Error("offline"))
        .mockResolvedValueOnce(stored())
        .mockRejectedValue(new Error("offline")),
    })
    const client = await renderForm()
    fill({ "Card ID": "c9" })
    await screen.findByDisplayValue("Typo")
    fill({ Name: "Draft", Illustrator: "Artist" })
    await chooseImage()

    await client.refetchQueries()
    const retry = await screen.findByRole("button", { name: "Retry lookup" })
    expect(value("Name")).toBe("Draft")
    expect(screen.getByRole("button", { name: "Save" })).toHaveProperty(
      "disabled",
      true
    )
    expect(screen.getByRole("button", { name: "Upload image" })).toHaveProperty(
      "disabled",
      true
    )
    save()
    upload()
    fireEvent.click(retry)
    await screen.findByText(EXISTING_CARD)
    expect(value("Card ID")).toBe("c9")
    expect(value("Name")).toBe("Draft")
    expect(value("Illustrator")).toBe("Artist")
    expect(value("Type")).toBe("Supporter")
    expect(value("Rarity")).toBe("r-2")
    expect(
      screen.getByRole("img", { name: "Preview of the chosen image" })
    ).toBeTruthy()
    expect(writes(calls)).toEqual([])

    fill({ "Card ID": "c10" })
    await screen.findByRole("button", { name: "Retry lookup" })
    expect(value("Name")).toBe("")
  })

  it("keeps edits to the same print when the refresh after updating fails", async () => {
    let finish!: (value: Response) => void
    const reply = new Promise<Response>((resolve) => {
      finish = resolve
    })
    stubApi({
      lookup: vi
        .fn<() => Response | Promise<Response>>(stored)
        .mockImplementationOnce(stored)
        .mockImplementationOnce(() => reply),
    })
    await renderForm()
    await enter("002", EXISTING_CARD)
    fill({ Name: "Corrected" })
    save()
    await screen.findByText(/Saved SM-P 002/)
    fill({ Name: "New draft" })
    finish(json(500, { status: 500 }))
    fireEvent.click(await screen.findByRole("button", { name: /Retry lookup/ }))
    await screen.findByText(EXISTING_CARD)
    expect(value("Name")).toBe("New draft")
  })

  it("sends a cleared illustrator as empty, since a PUT replaces the card", async () => {
    const calls = stubApi({ lookup: stored })
    await renderForm()
    await enter("002", EXISTING_CARD)

    fill({ Illustrator: "" })
    save()

    await screen.findByText(/Saved SM-P 002/)
    expect(JSON.parse(String(writes(calls)[0].body))).toMatchObject({
      illustrator: "",
    })
  })

  it("has no default rarity to fall back to, so the card keeps a chosen one", async () => {
    stubApi({ lookup: stored })
    await renderForm()
    await enter("002", EXISTING_CARD)

    expect(
      screen.queryByRole("option", { name: /Default \(Tanpa Tanda\)/ })
    ).toBeNull()
  })

  it("empties the form when the number moves to one with no card", async () => {
    stubApi({ lookup: (localId) => (localId === "002" ? stored() : missing()) })
    await renderForm()
    await enter("002", EXISTING_CARD)

    fill({ "Collector number": "003" })
    await screen.findByText(NEW_CARD)

    expect(value("Name")).toBe("")
    expect(value("Illustrator")).toBe("")
    expect(value("Rarity")).toBe("")
    expect(value("Type")).toBe("Pokémon")
  })
})

describe("CardForm same-number prints", () => {
  it("edits and uploads the chosen print by Card ID", async () => {
    const calls = stubApi({
      lookup: (_, cardId) =>
        cardId === "print-2"
          ? json(200, {
              data: {
                id: "print-2",
                expansionSetId: "set-1",
                localId: "M-P",
                name: "Finalist",
                category: "Trainer",
                tags: [],
                rarityId: "r-2",
                illustrator: "",
                imageUrl: "",
              },
            })
          : json(409, {
              status: 409,
              detail: "Several prints share this number",
            }),
    })
    await renderForm()
    fill({ "Expansion set": "set-1", "Collector number": "M-P" })
    await screen.findByText(/Could not check whether this card exists./)
    fill({ "Card ID": "print-2" })
    await screen.findByDisplayValue("Finalist")
    fill({ Name: "Finalist corrected" })
    save()
    await screen.findByText(/Saved SM-P M-P/)
    await chooseImage()
    upload()
    await screen.findByText(/Uploaded the image of SM-P M-P/)
    expect(writes(calls).map((call) => [call.method, call.path])).toEqual([
      ["PUT", "/admin/cards/print-2"],
      ["POST", "/admin/cards/print-2/image-upload"],
      ["PUT", "bucket"],
      ["POST", "/admin/cards/print-2/image-confirm"],
    ])
  })

  it("does not advance to another Card until its image upload finishes", async () => {
    let finish!: (response: Response) => void
    const reply = new Promise<Response>((resolve) => {
      finish = resolve
    })
    const calls = stubApi({ lookup: stored, confirm: () => reply })
    await renderForm()
    await enter("009", EXISTING_CARD)
    await chooseImage()
    upload()
    await vi.waitFor(() =>
      expect(calls.at(-1)?.path).toBe("/admin/cards/c9/image-confirm")
    )
    const advance = screen.getByRole("button", { name: "Save and next" })
    expect(advance).toHaveProperty("disabled", true)
    finish(json(200, { data: { id: "c9" } }))
    await screen.findByText(/Uploaded the image of SM-P 009/)
    expect(advance).toHaveProperty("disabled", false)
  })

  it.each(["print", "photo"])(
    "does not upload when the %s changes during decoding",
    async (change) => {
      const calls = stubApi({
        lookup: (_, id) =>
          json(200, {
            data: {
              id,
              expansionSetId: "set-1",
              localId: "M-P",
              name: id + " name",
              category: "Trainer",
              tags: [],
              rarityId: "r-2",
              illustrator: "",
              imageUrl: "",
            },
          }),
      })
      await renderForm()
      fill({ "Card ID": "print-A" })
      await screen.findByDisplayValue("print-A name")
      await chooseImage()
      let finishDecode!: (value: void) => void
      const decode = new Promise<void>((resolve) => {
        finishDecode = resolve
      })
      const decoder = vi.fn(async () => {
        await decode
        return { ...decoded, close: () => {} }
      })
      vi.stubGlobal("createImageBitmap", decoder)
      upload()
      await vi.waitFor(() => expect(decoder).toHaveBeenCalled())
      if (change === "print") {
        fill({ "Card ID": "print-B" })
        await screen.findByDisplayValue("print-B name")
      } else pickImage(new File(["new"], "new.png", { type: "image/png" }))
      finishDecode()
      await screen.findByText(/selection changed/i)
      expect(writes(calls)).toEqual([])
      expect(screen.getByRole("img", { name: /Preview/ })).not.toBeNull()
    }
  )

  it("never creates a Card when an explicit Card ID is missing", async () => {
    const calls = stubApi()
    await renderForm()
    fill({
      "Expansion set": "set-1",
      "Collector number": "M-P",
      "Card ID": "missing-print",
      Name: "Not a new Card",
    })
    await screen.findByText(/No Card matches this ID./)
    save()
    expect(writes(calls)).toEqual([])
  })
})

describe("CardForm image", () => {
  it("ignores an older file check after a newer photo passes validation", async () => {
    stubApi()
    await renderForm()
    let release: (
      bitmap: Pick<ImageBitmap, "width" | "height" | "close">
    ) => void = () => {}
    const oldClosed = vi.fn()
    const pending = new Promise<
      Pick<ImageBitmap, "width" | "height" | "close">
    >((resolve) => {
      release = resolve
    })
    const decoder = vi
      .fn()
      .mockImplementationOnce(() => pending)
      .mockResolvedValue({ width: 720, height: 1005, close: () => {} })
    vi.stubGlobal("createImageBitmap", decoder)
    pickImage(new File(["old"], "old.png", { type: "image/png" }))
    await vi.waitFor(() => expect(decoder).toHaveBeenCalledTimes(1))
    await chooseImage(new File(["new"], "new.png", { type: "image/png" }))
    release({ width: 1005, height: 720, close: oldClosed })
    await vi.waitFor(() => expect(oldClosed).toHaveBeenCalled())
    expect(screen.queryByRole("alert")).toBeNull()
    expect(
      screen.getByRole("img", { name: "Preview of the chosen image" })
    ).not.toBeNull()
  })
  it("links the image error on blur, focuses it on submit, and clears it for a valid photo", async () => {
    const calls = stubApi()
    await renderForm()
    const image = screen.getByLabelText("Image")
    fireEvent.blur(image)
    const error = await screen.findByRole("alert")
    expect(error.textContent).toMatch(/Choose an image file/)
    expect(image.getAttribute("aria-invalid")).toBe("true")
    expect(image.getAttribute("aria-describedby")?.split(" ")).toContain(
      error.id
    )
    upload()
    await vi.waitFor(() => expect(document.activeElement).toBe(image))
    await chooseImage()
    await vi.waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(image.getAttribute("aria-invalid")).toBe("false")
    expect(writes(calls)).toEqual([])
  })
  it("does not upload without an image file", async () => {
    const calls = stubApi()
    await renderForm()

    await enter("001")
    upload()

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /Choose an image file/
    )
    expect(writes(calls)).toEqual([])
  })

  it("uploads the image for the card at the set and number in the form", async () => {
    const calls = stubApi({
      lookup: () => json(200, { data: { id: "c1", category: "Pokémon" } }),
    })
    await renderForm()

    await enter("002", EXISTING_CARD)
    await chooseImage()
    upload()

    await screen.findByText(/Uploaded the image of SM-P 002/)
    expect(calls.map((c) => [c.method, c.path])).toEqual([
      ["GET", "/admin/cards"],
      ["POST", "/admin/cards/c1/image-upload"],
      ["PUT", "bucket"],
      ["POST", "/admin/cards/c1/image-confirm"],
    ])
    expect(screen.queryByRole("img")).toBeNull()
  })

  it("asks for the card's details first when there is no such card", async () => {
    const calls = stubApi()
    await renderForm()

    await enter("002")
    await chooseImage()
    upload()

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /no card SM-P 002 yet.*Save its details first/
    )
    expect(writes(calls)).toEqual([])
  })

  it.each([
    [
      "a wrong type",
      () => new File(["x"], "card.gif", { type: "image/gif" }),
      /JPEG, PNG or WebP/,
    ],
    [
      "an oversize file",
      () => {
        const file = new File(["x"], "card.png", { type: "image/png" })
        Object.defineProperty(file, "size", { value: MAX_IMAGE_BYTES + 1 })
        return file
      },
      /at most 10 MB/,
    ],
    [
      "wrong dimensions",
      () => {
        decoded = { width: 1005, height: 720 }
        return new File(["x"], "card.png", { type: "image/png" })
      },
      /portrait/,
    ],
  ])("rejects %s before anything is sent", async (_name, file, reason) => {
    const calls = stubApi()
    await renderForm()
    fill({ "Expansion set": "set-1", "Collector number": "005" })

    pickImage(file())

    expect((await screen.findByRole("alert")).textContent).toMatch(reason)
    expect(screen.queryByRole("img")).toBeNull()
    upload()
    expect((await screen.findByRole("alert")).textContent).toMatch(reason)
    await vi.waitFor(() =>
      expect(document.activeElement).toBe(screen.getByLabelText("Image"))
    )
    expect(writes(calls)).toEqual([])
  })

  it("previews the chosen image", async () => {
    stubApi()
    await renderForm()

    await chooseImage()

    expect(
      screen
        .getByRole("img", { name: "Preview of the chosen image" })
        .getAttribute("src")
    ).toBe("blob:preview")
  })

  it("keeps the photo after a refused upload and retries it", async () => {
    let attempts = 0
    const calls = stubApi({
      lookup: () => json(200, { data: { id: "c1", category: "Pokémon" } }),
      confirm: () =>
        ++attempts === 1
          ? json(422, { status: 422, detail: "not an image" })
          : json(200, { data: { id: "c1" } }),
    })
    await renderForm()

    await enter("004", EXISTING_CARD)
    await chooseImage()
    upload()

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /not an image/
    )
    await screen.findByRole("img", { name: "Preview of the chosen image" })
    upload()
    await screen.findByText(/Uploaded the image of SM-P 004/)
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.queryByRole("img")).toBeNull()
    expect(writes(calls).filter((call) => call.path === "bucket")).toHaveLength(
      2
    )
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:preview")
  })
})
