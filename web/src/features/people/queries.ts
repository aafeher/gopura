import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryCache,
} from "@pinia/colada";

import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";
import { tasksKey } from "../tasks/queries";

export type Person = components["schemas"]["Person"];
export type Manager = components["schemas"]["Manager"];
type Details = components["schemas"]["PersonDetails"];
type Wanted = Omit<components["schemas"]["NewInvitation"], "$schema">;

const listKey = "people";
const personKey = (id: string) => ["person", id];

/** The people that the search finds, page by page. */
export function usePeople(search: () => string) {
  return useInfiniteQuery({
    key: () => [listKey, search()],
    query: ({ pageParam, signal }) =>
      contentOf(
        api.GET("/api/v1/people", {
          params: {
            query: {
              ...(search() && { search: search() }),
              ...(pageParam && { cursor: pageParam }),
            },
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

/** One person. */
export function usePerson(id: string) {
  return useQuery({
    key: personKey(id),
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/people/{id}", { params: { path: { id } }, signal }),
      ),
  });
}

/** What the lists and the detail show is no longer right. */
function useChanged() {
  const cache = useQueryCache();
  return (person: Details) => {
    cache.setQueryData(personKey(person.id), person);
    void cache.invalidateQueries({ key: [listKey] });
    // Others show the name of their manager.
    void cache.invalidateQueries({ key: ["person"] });
    // The access of somebody who leaves can be a task.
    void cache.invalidateQueries({ key: tasksKey });
  };
}

/** What is shown may be out of date, because somebody else was faster or the change stopped halfway. */
function useFailed(id: string) {
  const cache = useQueryCache();
  return () => {
    void cache.invalidateQueries({ key: personKey(id) });
    void cache.invalidateQueries({ key: [listKey] });
  };
}

export function useInvite() {
  return useMutation({
    mutation: (body: Wanted) => contentOf(api.POST("/api/v1/people", { body })),
    onSuccess: useChanged(),
  });
}

export function useEdit(id: string) {
  return useMutation({
    mutation: (body: Omit<components["schemas"]["PersonChange"], "$schema">) =>
      contentOf(
        api.PUT("/api/v1/people/{id}", { params: { path: { id } }, body }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useSetAdministrator(id: string) {
  return useMutation({
    mutation: (administrator: boolean) =>
      contentOf(
        api.PUT("/api/v1/people/{id}/administrator", {
          params: { path: { id } },
          body: { administrator },
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useSetAuditor(id: string) {
  return useMutation({
    mutation: (auditor: boolean) =>
      contentOf(
        api.PUT("/api/v1/people/{id}/auditor", {
          params: { path: { id } },
          body: { auditor },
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
        api.PUT("/api/v1/people/{id}/active", {
          params: { path: { id } },
          body: { active },
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useSetLastDay(id: string) {
  return useMutation({
    mutation: (lastDay: string) =>
      contentOf(
        api.PUT("/api/v1/people/{id}/last-day", {
          params: { path: { id } },
          body: { ...(lastDay && { lastDay }) },
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}

export function useInviteAgain(id: string) {
  return useMutation({
    mutation: () =>
      contentOf(
        api.POST("/api/v1/people/{id}/invitation", {
          params: { path: { id } },
        }),
      ),
    onSuccess: useChanged(),
    onError: useFailed(id),
  });
}
