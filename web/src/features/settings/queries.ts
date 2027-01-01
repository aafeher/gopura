import { useMutation, useQuery, useQueryCache } from "@pinia/colada";

import { api, contentOf, done } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Colleague = Schemas["PersonName"];

const deputyKey = ["deputy"];

/** Who decides in the place of the person, and between which days somebody can. */
export function useDeputy() {
  return useQuery({
    key: deputyKey,
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/session/deputy", { signal })),
  });
}

export const shortestSearch = 2;

/** A few colleagues whose names contain the search. */
export function useColleagues(search: () => string) {
  return useQuery({
    key: () => ["colleagues", search()],
    enabled: () => search().length >= shortestSearch,
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/colleagues", {
          params: { query: { search: search() } },
          signal,
        }),
      ),
  });
}

/** What is shown is no longer right. */
function useChanged() {
  const cache = useQueryCache();
  return () => cache.invalidateQueries({ key: deputyKey });
}

export function useChooseDeputy() {
  const changed = useChanged();
  return useMutation({
    mutation: (body: Omit<Schemas["DeputyChoice"], "$schema">) =>
      done(api.PUT("/api/v1/session/deputy", { body })),
    // Without waiting: the form disappears with the answer, and moves the focus before that.
    onSettled: () => void changed(),
  });
}

export function useEndDeputy() {
  return useMutation({
    mutation: () => done(api.DELETE("/api/v1/session/deputy")),
    onSettled: useChanged(),
  });
}
