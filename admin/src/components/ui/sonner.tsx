import { useEffect, useRef, useState } from "react"
import { Toaster as Sonner, toast, useSonner } from "sonner"
import { useTheme } from "@/components/theme-provider"
import { cn } from "cn"

// Sonner injects unlayered styles; only conflicting utilities need priority.
const focus =
  "focus-visible:outline-solid! focus-visible:outline-2! focus-visible:outline-foreground! focus-visible:outline-offset-2"
const actionClasses = cn(
  "col-start-2 -col-end-1 h-auto! min-h-11 max-w-full text-toast! wrap-anywhere whitespace-normal",
  focus
)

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
        className="inset-x-0! toast-viewport! z-45! mx-auto! max-w-md transform-none! sonner-theme!"
        position="bottom-center"
        duration={Infinity}
        closeButton
        toastOptions={{
          closeButtonAriaLabel: "Dismiss notification",
          classNames: {
            toast: cn(
              "group/toast grid! w-full! grid-cols-toast items-start! gap-2! p-3! text-toast! wrap-anywhere",
              "max-h-toast touch-pan-y! overflow-y-auto"
            ),
            content: "col-start-2 row-start-1",
            icon: "col-start-1 row-start-1 mx-0! my-toast-icon group-data-[type=error]/toast:text-destructive",
            closeButton: cn(
              "static! col-start-3 row-start-1 size-11! transform-none! *:size-4.5",
              focus
            ),
            actionButton: actionClasses,
            cancelButton: actionClasses,
          },
        }}
      />
      {toasts.map(({ id, type, action, cancel }) =>
        (type === "success" || type === "info") && !action && !cancel ? (
          <RoutineTimer key={id} id={id} paused={hovered || focused} />
        ) : null
      )}
    </div>
  )
}
