# Frontend code conventions

These apply to every change in `frontend/` and `admin/`, whether made by the orchestrator or a component agent. Read `general.md` in this folder as well. A rule here holds across modules. How one module works lives in that file's header comment, and a decision with rejected alternatives lives in an ADR (see `general.md`).

A bullet marked **(user app)** names modules that exist only in `frontend/`; `admin/` has no equivalent, so it doesn't apply there. Every other bullet holds for both packages.

## General

- Extract a component once reuse is real, not in anticipation of it.
- Treat everything in the client bundle as public: render no unsanitized HTML and ship no secrets.
- When you couldn't verify a UI change in a browser, say so instead of claiming success.
- Treat `src/generated/**` (orval) and `src/routeTree.gen.ts` as build outputs. Change the source (the OpenAPI spec, the route files) and regenerate: `bun run codegen` for orval, and the TanStack Start Vite plugin rebuilds the route tree. orval `override.operations` keys are the spec's operationIds (`"search-catalog-cards"`), not the generated function names; a wrong key silently generates nothing.
- `.oxlintrc.json` is the source of truth for lint rules, including the `anti-slop/*` set. `bun run lint` must pass.
- Format proactively: run `bun run format` after editing so `bun run check` (Prettier) passes. `tools/oxlint/anti-slop` comes from an externally installed plugin, so it stays in `.prettierignore` and is never reformatted by hand.

## Routing and layout

- **(user app)** On public routes, read auth state with `useSession()` (no redirect) and gate features on `isAuthenticated`; only `requireAuth` under `_authenticated/` redirects. Guards read Clerk through `context.auth`, and a layout with such a guard sets `ssr: false`.
- **(user app)** Mirror the API's guest lock with `useIsGuest()` (`lib/session.ts`), which is true only once Clerk has loaded with nobody signed in, so a signed-in user never sees the lock flash up. Send every sign-in prompt on a public page through `SignInLink` with the page's own `location.href` as `redirect`, so signing in returns to the same view. Handle `login_required` (a 401 with that `code`) as a prompt, never a toast or generic error: `infinitePages` throws `LoginRequiredError` for it.
- **(user app)** Every redirect target must pass `isSameOriginPath` (`lib/route-guard.ts`) and is followed with `router.history.push`, since `navigate({ to })` doesn't take a query string.
- **(user app)** Drop user-scoped query data in `createSessionChangeHandler` (`lib/session.ts`), which reacts to Clerk's session changes, not in a mutation's `onSuccess`. Never store the Clerk session token.
- **(user app)** Hide user-scoped loader data as soon as the session changes, including while revalidation is pending. Reject responses from earlier sessions, including retries, and test session changes during an in-flight read.
- Lay out every page with `PageContainer` and `PageHeader` (`components/layout/`). Pages never render their own `main`, wrapper `div` or `h1`: each shell owns its single `main` landmark. The one exception, **(user app)**, is the scan route, a full-screen viewfinder that replaces the page header and breadcrumbs: it skips `PageContainer`, keeps an `sr-only` `PageHeader` for the single `h1` and the document title, and shows its own link back to the Collection.
- Every route sets its document title with `head: () => pageHead("<Name>")` (`lib/site.ts`); detail routes use the entity name from their `loader`. Indexing and Open Graph decisions are in ADR-0014.
- Name test files under `src/routes/` `-<name>.test.tsx`: the router plugin treats the `-` prefix as "not a route" and warns on any other file that doesn't export a `Route`.

## UI

- Format displayed dates with date helpers instead of showing bare date strings. In the user app, use `formatReleaseDate` and `formatAge` from `@/lib/date`. Keep ISO values in `<time dateTime>` attributes and native date inputs so browsers retain locale-based input display.
- Read and set the theme through `ThemeProvider` / `useTheme`; don't touch the `dark` class or `localStorage` directly.
- Use `text-muted-foreground` only where contrast is verified, and never `text-primary` (amber) for text on light surfaces. Style inline links with `text-foreground` and an underline.
- Make a whole card the click target with the stretched-link pattern: the title is the one `Link` whose `after:absolute after:inset-0` pseudo-element covers the `relative` card, and secondary actions sit above it with `relative z-10`. Don't nest interactive elements inside the link or wrap the card in an anchor.
- Render nav links, breadcrumbs and filter chips as plain links or buttons, never `ul`/`li`: e2e specs count results by `listitem`.

## Forms and feedback

- Use TanStack Form for app-owned editable fields, validation and submission. Reuse Orval's generated Zod request schemas. Add local checks for UI choices and shape differences. Parse values before sending them. Keep request versions and retry keys out of fields. Leave applied URL filters with Router.
- **(user app)** Reuse `useEventSave` (`lib/use-event-save.ts`) for Event, Round and Played Game saves. Use `SaveActions` (`lib/event-save-actions.tsx`) for their shared recovery controls. Don't copy acceptance or retry checks into forms. Keep Match save and Finish separate.
- Reuse `Field` and `FieldError`. Link invalid controls to their errors. Validate on blur and submit, including untouched fields on submit. Recheck visible errors during correction. Keep form, dialog, item and page errors in context. Offer Retry for failed page loads and keep progress inline.
- Give each outcome one owner. Handle both non-success HTTP responses and network failures. Display safe details, never raw error values. Branch on stable codes. Keep session expiry with its auth handler. Skip duplicate reports, obvious successes and background retry notices.
- Use the app's `components/ui/sonner` Toaster for non-form results that need a notice. Keep it bottom-center with a close button at every width. Pause the five-second success and info timer on hover or focus. Keep errors and notices with actions until dismissal or resolution.

## Data and caching

- Debounce with TanStack Pacer's `useDebouncer` (`@tanstack/react-pacer`), not hand-rolled `setTimeout`/`clearTimeout` timers; pass `onUnmount: (d) => d.flush()` when pending work must survive unmount, and call the latest handler through a ref to avoid stale closures.
- **(user app)** Edit quantities through `useQuantityBatch` + `QuantityControl`, and after a save patch the cached infinite list (`patchCollectionEntryQuantities`) instead of refetching it.
- **(user app)** Build a long list on the shared infinite-list stack (`lib/infinite-pages.ts`, `lib/infinite-*.ts`, `components/catalog/virtual-grid.tsx`) and read those files' header comments first. The URL carries filters only, never `page`.
- **(user app)** Infinite query keys start with `'infinite'`, so the plain key helper misses them. To invalidate a list, call `invalidateMasterInventory`, `invalidateCollectionEntries` or `invalidateCollectionCounts` (`lib/collections.ts`), and call `invalidateCollectionCounts` next to `invalidateMasterInventory` on every Inventory Entry change. Never invalidate with a bare key helper (a cache patch targets the infinite key on purpose).
- Bound every retry that an error starts (refetch on image error, reconnect, resubmit): cap the attempts or stop after the first failure, so a persistent error cannot loop.
- Keep `page` within range whenever the total can shrink (a delete, a filter, a refetch): a page past the last one renders an empty list, so clamp it down to the last page.
- A `select` result must be a plain object or array, never a `Map` or `Set`: structural sharing only preserves identity for plain values, and an effect keyed on `query.data` loops forever on a fresh `Map` each render.

## Testing

- **(user app)** Test an invalidation with real keys in a real `QueryClient` (`isInvalidated`), as `master-inventory.test.ts` and `collections.test.tsx` do, because a mocked `invalidateQueries` can't notice a prefix that misses.
- **(user app)** Virtualized lists render only a window of `listitem`s, so Playwright checks on them assert through the status line ("N of total cards loaded") or a request log, not `listitem` counts. Unit tests of virtualized components call `stubGridLayout()` (`src/test-grid-layout.ts`).
- **(user app)** Fake network functions in component tests of infinite lists must take a tick (`await new Promise((r) => setTimeout(r, 1))`), because the grid asks for the next page only after it renders a fetch as in flight. Playwright against the dev server can see a page requested twice (StrictMode remount), so assert the set of requested pages, not their counts.
- **(user app)** Playwright stubs of paginated API lists must include `meta: { total, page, limit }`, and stubbed CORS responses echo the request's `origin` header instead of hard-coding a port.
- **(user app)** Playwright on virtualized lists: click an in-viewport link when asserting scroll restoration, `locator.focus()` is not necessarily `:focus-visible`, and load every page first to test reaching the end by keyboard.
- **(user app)** Playwright checks of a layout's child routes reach them by client navigation, because the dev server renders a direct load on the server, where browser-level API stubs don't apply.
- **(user app)** Playwright specs that need a session sign in through `e2e/support/clerk-auth.ts` against the real Clerk development instance, never a stub of Clerk. Never `fill()` a credential. Put the describe under `{ tag: SIGNED_IN_TAG }` with `useSignedInSuite()`. Register API stubs before signing in. Why, and how it runs: `docs/agents/testing.md`.
