import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { onScopeDispose, watch } from "vue";

import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";

export type Application = components["schemas"]["Application"];
type Details = components["schemas"]["ApplicationDetails"];

const listKey = ["applications"];
const applicationKey = (id: string) => ["application", id];

/** All applications. They are few, so the page itself searches and sorts them. */
export function useApplications() {
  return useQuery({
    key: listKey,
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/applications", { signal })),
  });
}

/**
 * One application. It looks again until everything is set up, but not for longer than two minutes: every request counts as
 * use, and would keep the session alive.
 */
export function useApplication(id: string) {
  const cache = useQueryCache();
  const query = useQuery({
    key: applicationKey(id),
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/applications/{id}", {
          params: { path: { id } },
          signal,
        }),
      ),
  });
  let left = 0;
  watch(
    () => query.data.value?.version,
    () => (left = 60),
  );
  const again = setInterval(() => {
    // Another request would cancel the one that is under way.
    if (
      query.data.value?.ready !== false ||
      query.asyncStatus.value !== "idle" ||
      document.hidden ||
      left <= 0
    )
      return;
    left--;
    void query.refetch();
  }, 2000);
  onScopeDispose(() => {
    clearInterval(again);
  });
  // The list beside it may be older.
  watch(query.data, (now) => {
    const listed = cache
      .getQueryData<{ applications: Application[] }>(listKey)
      ?.applications.find((one) => one.id === id);
    if (
      now &&
      listed &&
      (listed.ready !== now.ready || listed.status !== now.status)
    )
      void cache.invalidateQueries({ key: listKey });
  });
  return query;
}

export function useSetActive(id: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: (active: boolean) =>
      contentOf(
        api.PUT("/api/v1/applications/{id}/active", {
          params: { path: { id } },
          body: { active },
        }),
      ),
    onSuccess: (application: Details) => {
      // An answer from before the change must not come after it.
      cache.cancelQueries({ key: applicationKey(id) });
      cache.setQueryData(applicationKey(id), application);
      void cache.invalidateQueries({ key: listKey });
    },
    // Somebody else may have been faster.
    onError: () => {
      void cache.invalidateQueries({ key: applicationKey(id) });
      void cache.invalidateQueries({ key: listKey });
    },
  });
}

/** The client secret, or a new one. No cache keeps it: it exists only where it is shown. */
export async function clientSecret(
  id: string,
  renew: boolean,
): Promise<string> {
  const path = { params: { path: { id } } };
  const answer = await contentOf(
    renew
      ? api.POST("/api/v1/applications/{id}/client-secret/renewal", path)
      : api.POST("/api/v1/applications/{id}/client-secret", path),
  );
  return answer.clientSecret;
}
