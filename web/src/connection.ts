import { readonly, ref } from "vue";

const lost = ref(false);

/** True while the browser is offline or the last call did not reach the portal. */
export const connectionLost = readonly(lost);

export function reportConnection(works: boolean): void {
  lost.value = !works;
}

export function watchConnection(): void {
  reportConnection(navigator.onLine);
  addEventListener("online", () => {
    reportConnection(true);
  });
  addEventListener("offline", () => {
    reportConnection(false);
  });
}
