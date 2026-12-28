import { createFileRoute } from "@tanstack/react-router"
import { MatchForm } from "@/components/matches/match-form"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches/new")({
  head: () => pageHead("New Match"),
  component: () => <MatchForm />,
})
