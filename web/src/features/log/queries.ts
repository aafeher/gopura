import { useInfiniteQuery, useQuery } from "@pinia/colada";

import { api, contentOf } from "../../api/client";
import type { components, operations } from "../../api/generated/schema";

export type Entry = components["schemas"]["LogEntry"];
export type Change = components["schemas"]["LogChange"];
type Query = NonNullable<operations["list-log-entries"]["parameters"]["query"]>;
export type Kind = NonNullable<Query["kind"]>;
/** What somebody wants to see. A missing part means everything. */
export type Filter = Pick<Query, "search" | "kind" | "since" | "until">;

/** What has happened, newest first, page by page. */
export function useLog(filter: () => Filter) {
  return useInfiniteQuery({
    key: () => ["log", { ...filter() }],
    query: ({ pageParam, signal }) =>
      contentOf(
        api.GET("/api/v1/log-entries", {
          params: {
            query: { ...filter(), ...(pageParam && { cursor: pageParam }) },
          },
          signal,
        }),
      ),
    initialPageParam: "",
    getNextPageParam: ({ next }) => next,
    // The earlier result stays until the next one is there.
    placeholderData: (before) => before,
  });
}

/** One entry with everything that was noted. */
export function useLogEntry(id: string) {
  return useQuery({
    key: ["log-entry", id],
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/log-entries/{id}", {
          params: { path: { id } },
          signal,
        }),
      ),
  });
}
