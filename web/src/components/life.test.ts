import { expect, test } from "vitest";

import { lifeOf } from "./life";

const today = "2027-03-10";

test.each([
  ["2027-03-09", -1, "over"],
  ["2027-03-10", 0, "soon"],
  ["2027-03-24", 14, "soon"],
  ["2027-03-25", 15, "running"],
])("an access until %s", (lastDay, daysLeft, state) => {
  expect(
    lifeOf({ since: "2027-01-01T10:00:00Z", lastDay, today }),
  ).toMatchObject({ daysLeft, state });
});

test("the bar shows what is left", () => {
  const restOf = (since: string, lastDay: string) =>
    lifeOf({ since, lastDay, today }).rest;
  expect(restOf("2027-03-10T09:00:00Z", "2027-04-10")).toBe(1);
  expect(restOf("2027-03-01", "2027-03-18")).toBe(0.5);
  // The last day itself is still a part of it.
  expect(restOf("2027-03-01", "2027-03-10")).toBeCloseTo(0.1);
  expect(restOf("2027-03-01", "2027-03-09")).toBe(0);
});
