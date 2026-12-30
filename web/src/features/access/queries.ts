import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryCache,
} from "@pinia/colada";

import { askAgain } from "../../api/again";
import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Assignment = Schemas["Assignment"];
export type AccessRequest = Schemas["AccessRequest"];
/** A role that somebody can ask for, with its application. */
export type Requestable = Schemas["RequestableRole"] & {
  application: Omit<Schemas["RequestableApplication"], "roles">;
};

const catalogKey = ["requestable-roles"];
const requestsKey = ["access-requests"];
const assignmentsKey = ["assignments"];

/** Everything that the person can ask for. It is not much, so the page itself searches and sorts it. */
export function useCatalog() {
  return useQuery({
    key: catalogKey,
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/requestable-roles", { signal })),
  });
}

/** What the person has asked for, newest first, page by page. */
export function useRequests() {
  return useInfiniteQuery({
    key: requestsKey,
    query: ({ pageParam, signal }) =>
      contentOf(
        api.GET("/api/v1/access-requests", {
          params: { query: { ...(pageParam && { cursor: pageParam }) } },
          signal,
        }),
      ),
    initialPageParam: "",
    getNextPageParam: ({ next }) => next,
  });
}

/** What the person has. It looks again until the applications know all of it. */
export function useAssignments() {
  const query = useQuery({
    key: assignmentsKey,
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/assignments", { signal })),
  });
  askAgain(
    query,
    ({ assignments }) =>
      assignments.some(({ status }) => status === "settingUp"),
    ({ assignments }) =>
      assignments.filter(({ status }) => status === "settingUp").length,
  );
  return query;
}

/** What is shown is no longer right, or may be out of date because somebody else was faster. */
function useChanged() {
  const cache = useQueryCache();
  return () =>
    Promise.all(
      [catalogKey, requestsKey, assignmentsKey].map((key) =>
        cache.invalidateQueries({ key }),
      ),
    );
}

export function useAskFor() {
  return useMutation({
    mutation: (body: Omit<Schemas["NewAccessRequest"], "$schema">) =>
      contentOf(api.POST("/api/v1/access-requests", { body })),
    // The page shows the request only when the catalog knows it.
    onSettled: useChanged(),
  });
}

export function useTakeBack(id: string) {
  return useMutation({
    mutation: () =>
      contentOf(
        api.POST("/api/v1/access-requests/{id}/cancellation", {
          params: { path: { id } },
        }),
      ),
    onSettled: useChanged(),
  });
}
