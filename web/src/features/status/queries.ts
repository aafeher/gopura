import { useMutation, useQuery, useQueryCache } from "@pinia/colada";

import { api, contentOf, done } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Check = Schemas["CheckResult"];
export type Difference = Schemas["Difference"];

/** Whether everything works that the installation depends on. */
export function useStatus() {
  return useQuery({
    key: ["status"],
    query: ({ signal }) => contentOf(api.GET("/api/v1/status", { signal })),
  });
}

const differencesKey = ["status", "differences"];

/** Where the access that people really have differs from what is approved. */
export function useDifferences() {
  return useQuery({
    key: differencesKey,
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/differences", { signal })),
  });
}

export function useCorrect(id: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: () =>
      done(
        api.POST("/api/v1/differences/{id}/correction", {
          params: { path: { id } },
        }),
      ),
    // Without waiting: the row says what has happened before it disappears.
    onSettled: () => void cache.invalidateQueries({ key: ["status"] }),
  });
}

/** Takes what is not there any more out of the list, before the portal is asked again. */
export function useForget() {
  const cache = useQueryCache();
  return (id: string) => {
    cache.setQueryData(
      differencesKey,
      (list: Schemas["DifferenceList"] | undefined) => ({
        differences: list?.differences.filter((one) => one.id !== id) ?? [],
      }),
    );
  };
}
