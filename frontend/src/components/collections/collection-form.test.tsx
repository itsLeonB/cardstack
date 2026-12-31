import { afterEach, describe, expect, it, vi } from "vitest"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { CollectionForm } from "./collection-form"

afterEach(() => cleanup())

async function fillAndSubmit({
  title,
  description,
  maxCardCount,
}: {
  title?: string
  description?: string
  maxCardCount?: string
}) {
  if (title !== undefined) {
    fireEvent.change(screen.getByLabelText("Title"), {
      target: { value: title },
    })
  }
  if (description !== undefined) {
    fireEvent.change(screen.getByLabelText("Description"), {
      target: { value: description },
    })
  }
  if (maxCardCount !== undefined) {
    fireEvent.change(screen.getByLabelText("Max card count"), {
      target: { value: maxCardCount },
    })
  }
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })
}

describe("CollectionForm", () => {
  it("validates on blur, checks all fields on submit, and clears corrected errors", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )
    const title = screen.getByLabelText("Title")
    const capacity = screen.getByLabelText("Max card count")
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.change(capacity, { target: { value: "-1" } })
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.blur(capacity)
    await waitFor(() =>
      expect(capacity.getAttribute("aria-invalid")).toBe("true")
    )
    expect(
      document.getElementById(capacity.getAttribute("aria-describedby")!)
        ?.textContent
    ).toContain("non-negative whole number")
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(title.getAttribute("aria-invalid")).toBe("true"))
    expect(document.activeElement).toBe(title)
    expect(onSubmit).not.toHaveBeenCalled()
    fireEvent.change(title, { target: { value: "  Box  " } })
    fireEvent.change(capacity, { target: { value: "" } })
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() =>
      expect(onSubmit).toHaveBeenCalledWith({
        title: "Box",
        description: undefined,
        maxCardCount: 0,
      })
    )
  })
  it("submits the trimmed title/description and a parsed maxCardCount", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({
      title: "  Vintage binder  ",
      description: "  Base Set only  ",
      maxCardCount: "50",
    })

    expect(onSubmit).toHaveBeenCalledWith({
      title: "Vintage binder",
      description: "Base Set only",
      maxCardCount: 50,
    })
  })

  it("sends maxCardCount 0 and omits description when left blank", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "Vintage binder" })

    expect(onSubmit).toHaveBeenCalledWith({
      title: "Vintage binder",
      description: undefined,
      maxCardCount: 0,
    })
  })

  it("rejects a blank title without calling onSubmit", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "   " })

    expect(onSubmit).not.toHaveBeenCalled()
    screen.getByText("Title is required.")
  })

  it("accepts an explicit 0 as no limit", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "Vintage binder", maxCardCount: "0" })

    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ maxCardCount: 0 })
    )
  })

  it("rejects a negative or non-integer maxCardCount without calling onSubmit", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "Vintage binder", maxCardCount: "-1" })

    expect(onSubmit).not.toHaveBeenCalled()
    screen.getByText("Max card count must be a non-negative whole number.")
  })

  it("rejects a maxCardCount above the backend's int32 cap", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "Vintage binder", maxCardCount: "2147483648" })

    expect(onSubmit).not.toHaveBeenCalled()
    screen.getByText("Max card count can't exceed 2,147,483,647.")
  })

  it("accepts a maxCardCount at the int32 cap", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    await fillAndSubmit({ title: "Vintage binder", maxCardCount: "2147483647" })

    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ maxCardCount: 2147483647 })
    )
  })

  it("hides the max card count on a binder and sends 0", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        showMaxCardCount={false}
        submitLabel="Save"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    expect(screen.queryByLabelText("Max card count")).toBeNull()
    await fillAndSubmit({ title: "Vintage binder" })

    expect(onSubmit).toHaveBeenCalledWith({
      title: "Vintage binder",
      description: undefined,
      maxCardCount: 0,
    })
  })

  it("pre-fills edit fields and clears an existing capacity on submission", async () => {
    const onSubmit = vi.fn()
    render(
      <CollectionForm
        initialValues={{
          title: "Vintage binder",
          description: "Base Set only",
          maxCardCount: "50",
        }}
        submitLabel="Save changes"
        pendingLabel="Saving..."
        isPending={false}
        onSubmit={onSubmit}
      />
    )

    // SAFETY: these labeled fields are all rendered as <input> elements.
    expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe(
      "Vintage binder"
    )
    // SAFETY: these labeled fields are all rendered as <input> elements.
    expect(
      (screen.getByLabelText("Description") as HTMLInputElement).value
    ).toBe("Base Set only")
    // SAFETY: these labeled fields are all rendered as <input> elements.
    expect(
      (screen.getByLabelText("Max card count") as HTMLInputElement).value
    ).toBe("50")
    fireEvent.change(screen.getByLabelText("Max card count"), {
      target: { value: "" },
    })
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Save changes" }))
    })
    expect(onSubmit).toHaveBeenCalledWith({
      title: "Vintage binder",
      description: "Base Set only",
      maxCardCount: 0,
    })
  })
})
