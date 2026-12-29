import { createFileRoute } from "@tanstack/react-router"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches/")({
  head: () => pageHead("Matches"),
  component: () => (
    <div className="flex flex-col gap-3 py-6">
      <h2 className="text-xl font-semibold">Your played games</h2>
      <p className="max-w-prose text-sm text-muted-foreground">
        Open a Match to review it or resume an In Progress record. New Match
        starts a separate record without changing the cards you own.
      </p>
    </div>
  ),
})
