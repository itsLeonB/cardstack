import { useEffect, useRef, useState } from "react"
import { Toaster as Sonner, toast, useSonner } from "sonner"
import { useTheme } from "@/components/theme-provider"
import "./sonner.css"

// Sonner pauses on hover and its hotkey, but not when Tab moves to Close.
function RoutineTimer({
  id,
  paused,
}: {
  id: string | number
  paused: boolean
}) {
  const remaining = useRef(5000)
  useEffect(() => {
    if (paused) return
    const start = performance.now()
    const timer = setTimeout(() => toast.dismiss(id), remaining.current)
    return () => {
      clearTimeout(timer)
      remaining.current -= performance.now() - start
    }
  }, [id, paused])
  return null
}

export function Toaster() {
  const { theme } = useTheme()
  const { toasts } = useSonner()
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const region = useRef<HTMLElement>(null)

  useEffect(() => {
    const viewport = window.visualViewport
    if (!viewport) return
    const update = () => {
      const inset = Math.max(
        0,
        window.innerHeight - viewport.height - viewport.offsetTop
      )
      region.current?.style.setProperty("--keyboard", `${inset}px`)
      region.current?.style.setProperty(
        "--visible-height",
        `${viewport.height}px`
      )
    }
    update()
    viewport.addEventListener("resize", update)
    viewport.addEventListener("scroll", update)
    return () => {
      viewport.removeEventListener("resize", update)
      viewport.removeEventListener("scroll", update)
    }
  }, [])

  useEffect(() => {
    // Removing the focused close button need not dispatch blur.
    if (!region.current?.contains(document.activeElement)) setFocused(false)
    if (!toasts.length) setHovered(false)
  }, [toasts])

  return (
    <div
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
    >
      <Sonner
        ref={region}
        theme={theme}
        className="toaster"
        position="bottom-center"
        duration={Infinity}
        closeButton
        toastOptions={{ closeButtonAriaLabel: "Dismiss notification" }}
      />
      {toasts.map(({ id, type, action, cancel }) =>
        (type === "success" || type === "info") && !action && !cancel ? (
          <RoutineTimer key={id} id={id} paused={hovered || focused} />
        ) : null
      )}
    </div>
  )
}
