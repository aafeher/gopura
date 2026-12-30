import { computed } from "vue";
import { useRoute } from "vue-router";

/** What somebody searches in a list. It stands in the address, so that it can be linked. */
export function useSearch() {
  const route = useRoute();
  return computed(() =>
    typeof route.query["search"] === "string" ? route.query["search"] : "",
  );
}
