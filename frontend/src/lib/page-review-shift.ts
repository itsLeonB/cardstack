/** `leaf` is the Leaf number the new Leaf takes, or the removed Leaf's number. */
export type LeafChange =
  { kind: "add"; leaf: number } | { kind: "remove"; leaf: number }

export interface PageReviewShift {
  /** Pages whose reviews go: the removed Leaf's own two Pages. */
  discard: number[]
  /** Renames in the order to run them, so each target is free when written. */
  renames: { from: number; to: number }[]
}

export function planPageReviewShift(
  pages: number[],
  change: LeafChange
): PageReviewShift {
  const front = 2 * change.leaf - 1
  if (change.kind === "add") {
    // Pages from the new Leaf's front on move up, the highest first so each
    // target is free.
    const moved = pages.filter((page) => page >= front).sort((a, b) => b - a)
    return {
      discard: [],
      renames: moved.map((page) => ({ from: page, to: page + 2 })),
    }
  }
  // The removed Leaf's Pages go first, so the Pages after it can move down,
  // the lowest first.
  const moved = pages.filter((page) => page > front + 1).sort((a, b) => a - b)
  return {
    discard: pages.filter((page) => page === front || page === front + 1),
    renames: moved.map((page) => ({ from: page, to: page - 2 })),
  }
}
