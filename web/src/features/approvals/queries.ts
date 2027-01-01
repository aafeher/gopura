import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { tasksKey } from "../tasks/queries";

import { api, contentOf, done } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Approval = Schemas["Approval"];
export type Result = Schemas["Decision"]["result"];

const approvalsKey = ["approvals"];

/** The requests that wait for the person, oldest first. */
export function useApprovals() {
  return useQuery({
    key: approvalsKey,
    query: ({ signal }) => contentOf(api.GET("/api/v1/approvals", { signal })),
  });
}

export function useDecide(id: string) {
  const cache = useQueryCache();
  return useMutation({
    mutation: (body: Schemas["Decision"]) =>
      done(
        api.POST("/api/v1/access-requests/{id}/decision", {
          params: { path: { id } },
          body,
        }),
      ),
    // The request is gone from the list at once, and not only with the next answer.
    onSuccess: () => {
      cache.setQueryData(
        approvalsKey,
        (before: Schemas["ApprovalList"] | undefined) =>
          before && {
            ...before,
            approvals: before.approvals.filter((one) => one.id !== id),
          },
      );
    },
    // After a failure too: somebody else may have been faster.
    onSettled: () => {
      void cache.invalidateQueries({ key: approvalsKey });
      // Perhaps the same person has to set it up.
      void cache.invalidateQueries({ key: tasksKey });
    },
  });
}
