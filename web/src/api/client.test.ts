import { expect, test } from "vitest";

import { connectionLost } from "../connection";
import { api } from "./client";

function answer(response: Response) {
  return api.GET("/api/v1/session", {
    baseUrl: "https://portal.example",
    fetch: () => Promise.resolve(response),
  });
}

function problem(body: object, contentType: string) {
  return new Response(JSON.stringify(body), {
    status: 401,
    headers: { "Content-Type": contentType },
  });
}

// The proxy answers like this while the portal restarts.
test.each([
  [
    "no content",
    new Response(null, { status: 502, headers: { "Content-Length": "0" } }),
  ],
  ["empty content", new Response("", { status: 502 })],
  [
    "a page",
    new Response("<h1>Bad gateway</h1>", {
      status: 502,
      headers: { "Content-Type": "text/html" },
    }),
  ],
  [
    "JSON of somebody else",
    Response.json({ message: "bad gateway" }, { status: 502 }),
  ],
])(
  "a failure that is not from the portal becomes a problem: %s",
  async (_, response) => {
    const { data, error } = await answer(response);
    expect(data).toBeUndefined();
    expect(error).toMatchObject({ status: 502, code: "server.failed" });
  },
);

test.each([
  "application/problem+json",
  "application/problem+json; charset=utf-8",
])("a problem of the portal stays as it is: %s", async (contentType) => {
  const body = { status: 401, title: "Unauthorized", code: "session.missing" };
  const { error } = await answer(problem(body, contentType));
  expect(error).toEqual(body);
});

test("a success stays as it is", async () => {
  const { data, error } = await answer(
    Response.json({ personId: "7", displayName: "Example Person" }),
  );
  expect(error).toBeUndefined();
  expect(data).toEqual({ personId: "7", displayName: "Example Person" });
});

test("a call that does not reach the portal rejects and is reported", async () => {
  const fail = (error: Error) =>
    api.GET("/api/v1/session", {
      baseUrl: "https://portal.example",
      fetch: () => Promise.reject(error),
    });
  const aborted = new DOMException("", "AbortError");
  await expect(fail(aborted)).rejects.toBe(aborted);
  expect(connectionLost.value).toBe(false);
  await expect(fail(new TypeError("Failed to fetch"))).rejects.toThrow();
  expect(connectionLost.value).toBe(true);
  await answer(new Response(null, { status: 502 }));
  expect(connectionLost.value).toBe(false);
});
