import { useQuery } from "@pinia/colada";

import { api, contentOf } from "../../api/client";
import type { components } from "../../api/generated/schema";

type Schemas = components["schemas"];
export type Report = Schemas["Report"];
export type Held = Schemas["ReportAccess"];

/** Who had access on a day. An empty day is today. */
export function useReport(day: () => string) {
  return useQuery({
    key: () => ["report", day()],
    query: ({ signal }) =>
      contentOf(
        api.GET("/api/v1/report", {
          params: { query: day() ? { day: day() } : {} },
          signal,
        }),
      ),
  });
}
