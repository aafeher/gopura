// The administrator whom the settings of the installation name. prepare.ts has signed them in for the first time.
import { administer } from "./engine";
import { administratorSession } from "./people";
import { expect, test } from "./test";

test.use({ storageState: administratorSession });

test("the first administrator is one, and the start password is gone", async ({
  page,
}) => {
  const session = await page.request.get("/api/v1/session");
  expect(await session.json()).toMatchObject({
    displayName: "Dóra Nagy",
    administrator: true,
  });
  const [first] = (await administer("GET", "/users?username=first")) as {
    requiredActions: string[];
  }[];
  expect(first?.requiredActions).toEqual([]);
});
