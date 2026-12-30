import type { UseQueryReturn } from "@pinia/colada";
import { onScopeDispose, watch } from "vue";

/**
 * Asks again every two seconds as long as something is not finished, but not for longer than two minutes after the last
 * change: every request counts as use, and would keep the session alive.
 */
export function askAgain<Data>(
  { data, asyncStatus, refetch }: UseQueryReturn<Data>,
  unfinished: (data: Data) => boolean,
  state: (data: Data) => unknown,
): void {
  let left = 0;
  watch(
    () => data.value && state(data.value),
    () => (left = 60),
    // After a change the answer is there before the page.
    { immediate: true },
  );
  const again = setInterval(() => {
    // Another request would cancel the one that is under way.
    if (
      !data.value ||
      !unfinished(data.value) ||
      asyncStatus.value !== "idle" ||
      document.hidden ||
      left <= 0
    )
      return;
    left--;
    void refetch();
  }, 2000);
  onScopeDispose(() => {
    clearInterval(again);
  });
}
