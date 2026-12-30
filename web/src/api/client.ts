import createClient, { type Middleware } from "openapi-fetch";

import { reportConnection } from "../connection";
import type { components, paths } from "./generated/schema";

/** What a failed request returns as "error". The interface has a text for each code. */
export type Problem = components["schemas"]["Problem"];

// While the portal restarts, the proxy answers in its place, with a page or with nothing.
// Without this, "error" would be a text or missing, although the types promise a Problem.
const foreignFailures: Middleware = {
  onError({ error }) {
    // A call that was cancelled says nothing about the connection.
    if (error instanceof DOMException && error.name === "AbortError") return;
    reportConnection(false);
  },
  onResponse({ response }) {
    reportConnection(true);
    if (
      response.ok ||
      response.headers
        .get("Content-Type")
        ?.startsWith("application/problem+json")
    )
      return undefined;
    const problem: Problem = {
      status: response.status,
      title: response.statusText,
      code: "server.failed",
    };
    return Response.json(problem, { status: response.status });
  },
};

/**
 * The only way to the API. It calls the host that the page came from.
 * A call rejects if there is no connection, or if a successful answer is not JSON.
 */
export const api = createClient<paths>();
api.use(foreignFailures);

/** The answer to a call was a problem. */
export class RequestFailed extends Error {
  constructor(readonly problem: Problem) {
    super(problem.code);
  }
}

/** Returns the content of an answer, for the queries. They expect that a failure is thrown. */
export async function contentOf<T>(
  call: Promise<{ data?: T; error?: Problem }>,
): Promise<T> {
  const { data, error } = await call;
  if (data === undefined)
    throw error ? new RequestFailed(error) : new Error("no content");
  return data;
}

/** The same for a call whose answer has no content. */
export async function done(call: Promise<{ error?: Problem }>): Promise<void> {
  const { error } = await call;
  if (error) throw new RequestFailed(error);
}
