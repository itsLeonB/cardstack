import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { toast } from "sonner"
import {
  createRootRoute,
  createRouter,
  createMemoryHistory,
  RouterContextProvider,
} from "@tanstack/react-router"
import { ThemeProvider } from "@/components/theme-provider"
import { Toaster } from "./sonner"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const tick = (ms: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })

it("counts five seconds outside hover and focus, even after dismissing the focused notice", async () => {
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }))
  vi.useFakeTimers()
  const router = createRouter({
    routeTree: createRootRoute(),
    history: createMemoryHistory(),
  })
  render(
    <RouterContextProvider router={router}>
      <ThemeProvider>
        <Toaster />
      </ThemeProvider>
    </RouterContextProvider>
  )
  act(() => {
    toast.success("Saved")
  })
  await tick(50)
  await tick(2000)
  const saved = screen.getByText("Saved")
  fireEvent.mouseEnter(saved)
  await tick(6000)
  screen.getByText("Saved")
  fireEvent.mouseLeave(saved)
  act(() => {
    toast.error("Offline")
  })
  await tick(50)
  const close = screen.getAllByRole("button", {
    name: "Dismiss notification",
  })[0]
  act(() => close.focus())
  await tick(6000)
  screen.getByText("Saved")
  screen.getByText("Offline")
  fireEvent.click(close)
  await tick(500)
  await tick(100)
  await tick(2100)
  expect(screen.queryByText("Offline")).toBeNull()
  screen.getByText("Saved")
  await tick(1000)
  await tick(500)
  expect(screen.queryByText("Saved")).toBeNull()
})
