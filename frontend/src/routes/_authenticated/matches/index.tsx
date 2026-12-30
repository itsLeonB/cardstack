import { createFileRoute } from "@tanstack/react-router"
import { EventWorkspace } from "@/components/matches/event-workspace"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches/")({
  head: () => pageHead("Matches"),
  component: EventsPage,
})

function EventsPage() {
  const selection = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <EventWorkspace
      selection={selection}
      onSelect={(search) => {
        void navigate({ search })
      }}
    />
  )
}
