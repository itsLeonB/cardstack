import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { QuantityControl } from "./quantity-control"

afterEach(cleanup)

describe("QuantityControl", () => {
  it.each(["", "-1", "1.5", "2147483648"])(
    "shows an associated error only after blur for %j and clears it on correction",
    async (text) => {
      const user = userEvent.setup()
      const onChange = vi.fn()
      render(
        <QuantityControl cardName="Pikachu" value={2} onChange={onChange} />
      )
      const input = screen.getByRole("spinbutton", {
        name: "Quantity of Pikachu",
      })
      expect(screen.queryByRole("alert")).toBeNull()
      fireEvent.change(input, { target: { value: text } })
      expect(screen.queryByRole("alert")).toBeNull()
      expect(onChange).not.toHaveBeenCalled()
      fireEvent.blur(input)
      const error = await screen.findByRole("alert")
      expect(input.getAttribute("aria-invalid")).toBe("true")
      expect(input.getAttribute("aria-describedby")).toBe(error.id)
      // SAFETY: the spinbutton is the native quantity input.
      expect((input as HTMLInputElement).value).toBe(text)
      await user.clear(input)
      await user.type(input, "3")
      expect(screen.queryByRole("alert")).toBeNull()
      expect(input.getAttribute("aria-invalid")).toBe("false")
      expect(onChange).toHaveBeenLastCalledWith(3)
    }
  )
})
