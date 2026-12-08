import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { CatalogFilterPanel } from "./filter-panel"
import type { CatalogFilters } from "@/lib/catalog-search"

afterEach(() => cleanup())

function value(label: string) {
  const input = screen.getByLabelText(label)
  if (!(input instanceof HTMLInputElement))
    throw new Error(`${label} is not an input`)
  return input.value
}

function panel(search: CatalogFilters) {
  return (
    <CatalogFilterPanel
      search={search}
      facets={undefined}
      series={[]}
      onChange={vi.fn()}
      onClear={vi.fn()}
    />
  )
}

describe("CatalogFilterPanel", () => {
  it("clears unsubmitted text even when no URL filters apply", () => {
    render(panel({}))
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull()
    fireEvent.change(screen.getByLabelText("Card name"), {
      target: { value: "Pika" },
    })
    fireEvent.change(screen.getByLabelText("Card number"), {
      target: { value: "025" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }))
    expect(value("Card name")).toBe("")
    expect(value("Card number")).toBe("")
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull()
  })

  it("resyncs the text inputs when the URL changes from outside the panel", () => {
    const { rerender } = render(panel({ name: "Pika", localId: "001" }))
    expect(value("Card name")).toBe("Pika")

    rerender(panel({ name: "Char" }))

    expect(value("Card name")).toBe("Char")
    expect(value("Card number")).toBe("")
  })
})
