import { nextTick } from "vue";

/** Moves the focus to the title of the page that appears now, so that screen readers read it. */
export function focusTitle(): void {
  void nextTick(() => {
    document.querySelector<HTMLElement>("h1")?.focus();
  });
}
