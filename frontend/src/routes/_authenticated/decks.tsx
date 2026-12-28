import { createFileRoute, Outlet } from "@tanstack/react-router"
import { useDeckSessionVersion } from "@/lib/decks"

export const Route = createFileRoute("/_authenticated/decks")({
  component: DecksLayout,
})

function DecksLayout() {
  const version = useDeckSessionVersion()
  return <Outlet key={version} />
}
