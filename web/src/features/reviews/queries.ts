import { useMutation, useQuery, useQueryCache } from "@pinia/colada";

import { api, contentOf, done } from "../../api/client";
import type { components } from "../../api/generated/schema";
import { tasksKey } from "../tasks/queries";

type Schemas = components["schemas"];
export type Review = Schemas["ReviewSummary"];
export type Item = Schemas["ReviewItem"];
export type Result = Schemas["ReviewDecision"]["result"];

export const reviewsKey = ["reviews"];
const reviewKey = (id: string) => ["review", id];

/** The open reviews in which the person may decide. What is due first is the first. */
export function useReviews() {
  return useQuery({
    key: reviewsKey,
    query: ({ signal }) => contentOf(api.GET("/api/v1/reviews", { signal })),
  });
}

/** One review with everything that is in it, also after it is closed. */
export function useReview(id: string) {
  return useQuery({
    key: reviewKey(id),
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/reviews/{id}", { params: { path: { id } }, signal }),
      ),
  });
}

export function useDecide(id: string, assignmentId: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: async (result: Result) => {
      await done(
        api.POST("/api/v1/reviews/{id}/items/{assignmentId}/decision", {
          params: { path: { id, assignmentId } },
          body: { result },
        }),
      );
      // The row shows the result before the next one gets the focus.
      await cache.invalidateQueries({ key: reviewKey(id) });
    },
    // After a failure the page reads the review again: somebody else may have been faster.
    onSettled: () => {
      void cache.invalidateQueries({ key: reviewsKey });
      // What has ended can be a task for somebody.
      void cache.invalidateQueries({ key: tasksKey });
    },
  });
}
