/** Brands listed before anyone asks for more. */
export const first = 8;
/** Brands each "Show more" adds. A row holds up to 25 elements, so mounting a few thousand at once freezes the page. */
export const step = 50;

/** How many of a list of total are listed under a limit, how many "Show more" adds next, and whether there is anything to fold away. */
export function shown(total: number, limit: number) {
  const count = Math.min(total, limit);
  return { count, more: Math.min(step, total - count), fewer: count > first };
}
