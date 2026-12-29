import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryCache,
} from "@pinia/colada";

import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";

export type Person = components["schemas"]["Person"];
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

/** One person. Until the answer is there, it is what the list knows. */
export function usePerson(id: string, known: () => Person | undefined) {
  return useQuery({
    key: personKey(id),
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/people/{id}", { params: { path: { id } }, signal }),
      ),
    placeholderData: known,
  });
}

/** What the lists and the detail show is no longer right. */
function useChanged() {
  const cache = useQueryCache();
  return (person: Person) => {
    cache.setQueryData(personKey(person.id), person);
    void cache.invalidateQueries({ key: [listKey] });
  };
}

export function useInvite() {
  return useMutation({
    mutation: (body: Wanted) => contentOf(api.POST("/api/v1/people", { body })),
    onSuccess: useChanged(),
  });
}

export function useInviteAgain(id: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: () =>
      contentOf(
        api.POST("/api/v1/people/{id}/invitation", {
          params: { path: { id } },
        }),
      ),
    onSuccess: useChanged(),
    // The earlier invitation may be gone already, or the person has signed in.
    onError: () => {
      void cache.invalidateQueries({ key: personKey(id) });
      void cache.invalidateQueries({ key: [listKey] });
    },
  });
}
