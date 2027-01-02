import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { watch } from "vue";

import { askAgain } from "../../api/again";
import { api, contentOf, RequestFailed } from "../../api/client";
import type { components } from "../../api/generated/schema";
import { reviewsKey } from "../reviews/queries";

export type Application = components["schemas"]["Application"];
export type Details = components["schemas"]["ApplicationDetails"];
type Schemas = components["schemas"];
type Body<Name extends keyof Schemas> = Omit<Schemas[Name], "$schema">;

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

/** One application. It looks again until everything is set up. */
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
  askAgain(
    query,
    ({ ready }) => !ready,
    ({ version }) => version,
  );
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

/** The same for a page that only needs the roles, of an application that can change. */
export function useRolesOf(id: () => string) {
  return useQuery({
    key: () => applicationKey(id()),
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/applications/{id}", {
          params: { path: { id: id() } },
          signal,
        }),
      ),
  });
}

/** What the list and the detail show is no longer right. */
function useChanged() {
  const cache = useQueryCache();
  return (application: Details) => {
    // An answer from before the change must not come after it.
    cache.cancelQueries({ key: applicationKey(application.id) });
    cache.setQueryData(applicationKey(application.id), application);
    void cache.invalidateQueries({ key: listKey });
  };
}

/** What is shown may be out of date, because somebody else was faster. */
function useFailed(id: string) {
  const cache = useQueryCache();
  return () => {
    void cache.invalidateQueries({ key: applicationKey(id) });
    void cache.invalidateQueries({ key: listKey });
  };
}

export function useAdd() {
  const cache = useQueryCache();
  return useMutation({
    mutation: (body: Body<"NewApplication">) =>
      contentOf(api.POST("/api/v1/applications", { body })),
    onSuccess: useChanged(),
    // Without an answer it may have been added all the same.
    onError: () => {
      void cache.invalidateQueries({ key: listKey });
    },
  });
}

export function useEdit(id: string) {
  return useMutation({
    mutation: (body: Body<"ApplicationChange">) =>
      contentOf(
        api.PUT("/api/v1/applications/{id}", {
          params: { path: { id } },
          body,
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useSetActive(id: string) {
  return useMutation({
    mutation: (active: boolean) =>
      contentOf(
        api.PUT("/api/v1/applications/{id}/active", {
          params: { path: { id } },
          body: { active },
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useAddRole(id: string) {
  return useMutation({
    mutation: (body: Body<"NewRole">) =>
      contentOf(
        api.POST("/api/v1/applications/{id}/roles", {
          params: { path: { id } },
          body,
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useEditRole(id: string, roleId: string) {
  return useMutation({
    mutation: (body: Body<"RoleChange">) =>
      contentOf(
        api.PUT("/api/v1/applications/{id}/roles/{roleId}", {
          params: { path: { id, roleId } },
          body,
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useAddExclusion(id: string) {
  return useMutation({
    mutation: (body: Body<"NewExclusion">) =>
      contentOf(
        api.POST("/api/v1/applications/{id}/exclusions", {
          params: { path: { id } },
          body,
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

/** If somebody else has ended it in the meantime, that is what was wanted. */
async function endExclusion(id: string, exclusionId: string) {
  try {
    return await contentOf(
      api.DELETE("/api/v1/applications/{id}/exclusions/{exclusionId}", {
        params: { path: { id, exclusionId } },
      }),
    );
  } catch (error) {
    if (
      !(error instanceof RequestFailed) ||
      error.problem.code !== "request.not_found"
    )
      throw error;
    return contentOf(
      api.GET("/api/v1/applications/{id}", { params: { path: { id } } }),
    );
  }
}

export function useEndExclusion(id: string) {
  return useMutation({
    mutation: (exclusionId: string) => endExclusion(id, exclusionId),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useBeginReview(id: string) {
  const cache = useQueryCache();
  const changed = useChanged();
  return useMutation({
    mutation: () =>
      contentOf(
        api.POST("/api/v1/applications/{id}/reviews", {
          params: { path: { id } },
        }),
      ),
    onSuccess: (application: Details) => {
      changed(application);
      void cache.invalidateQueries({ key: reviewsKey });
    },
    onError: useFailed(id),
  });
}

/** With it an application that uses SAML checks the answers. It changes only with the key of the sign-in service. */
export function useSamlCertificate() {
  return useQuery({
    key: ["saml-certificate"],
    query: ({ signal }) =>
      contentOf(api.GET("/api/v1/saml-certificate", { signal })),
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
