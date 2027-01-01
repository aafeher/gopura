import { useMutation, useQuery, useQueryCache } from "@pinia/colada";

import { api, contentOf, done } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Task = Schemas["Task"];

export const tasksKey = ["tasks"];

/** What the person can do by hand in applications that the portal cannot reach. What waits longest is the first. */
export function useTasks() {
  return useQuery({
    key: tasksKey,
    query: ({ signal }) => contentOf(api.GET("/api/v1/tasks", { signal })),
  });
}

export function useFinish(id: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: () =>
      done(
        api.POST("/api/v1/tasks/{id}/completion", {
          params: { path: { id } },
        }),
      ),
    // Without waiting: the row says what has happened before it disappears.
    onSettled: () => void cache.invalidateQueries({ key: tasksKey }),
  });
}

/** Takes what is done out of the list, before the portal is asked again. */
export function useForget() {
  const cache = useQueryCache();
  return (id: string) => {
    cache.setQueryData(tasksKey, (list: Schemas["TaskList"] | undefined) => ({
      tasks: list?.tasks.filter((one) => one.id !== id) ?? [],
    }));
  };
}
