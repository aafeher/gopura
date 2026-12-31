import { useQuery } from "@pinia/colada";

import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";

export type Check = components["schemas"]["CheckResult"];

/** Whether everything works that the installation depends on. */
export function useStatus() {
  return useQuery({
    key: ["status"],
    query: ({ signal }) => contentOf(api.GET("/api/v1/status", { signal })),
  });
}
