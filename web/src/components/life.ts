const day = 24 * 60 * 60 * 1000;
/** From here on somebody should think of what comes after. */
export const soonDays = 14;

/** Where an access stands on a day of the organization. The last day belongs to it. */
export function lifeOf(access: {
  since: string;
  lastDay: string;
  today: string;
}) {
  const now = Date.parse(access.today);
  const end = Date.parse(access.lastDay);
  const daysLeft = Math.round((end - now) / day);
  const state =
    daysLeft < 0 ? "over" : daysLeft <= soonDays ? "soon" : "running";
  // What was granted today has all of it left.
  const since = Math.min(Date.parse(access.since), now);
  return {
    daysLeft,
    state,
    /** The part that is left, from 0 to 1. */
    rest: state === "over" ? 0 : (end + day - now) / (end + day - since),
  } as const;
}
