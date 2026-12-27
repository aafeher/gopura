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
