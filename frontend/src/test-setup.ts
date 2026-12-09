import { configure } from "@testing-library/react"
import { beforeEach } from "vitest"

// jsdom lacks Web Locks. Tests share one origin and exercise only exclusive, ifAvailable requests.
beforeEach(() => {
  const held = new Set<string>()
  Object.defineProperty(navigator, "locks", {
    configurable: true,
    value: {
      async request<T>(
        name: string,
        _options: LockOptions,
        callback: (lock: Lock | null) => T | Promise<T>
      ): Promise<T> {
        if (held.has(name)) return callback(null)
        held.add(name)
        try {
          return await callback({ name, mode: "exclusive" })
        } finally {
          held.delete(name)
        }
      },
    },
  })
})

// The first RouterProvider load in each test file takes 1-2.5s cold (about
// 50ms afterwards), which blows RTL's 1s default for findBy*/waitFor. Stay
// under vitest's 5s test timeout so a real failure still reports its own message.
configure({ asyncUtilTimeout: 4000 })

// jsdom has no ResizeObserver; the virtual grid reads layout through one. Tests
// that need layout stub `getBoundingClientRect` and fire callbacks themselves.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
}
