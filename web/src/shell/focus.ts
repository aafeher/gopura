import { nextTick } from "vue";

/** Moves the focus to the title of the page that appears now, so that screen readers read it. */
export function focusTitle(): void {
  void nextTick(() => {
    // Where a detail is open beside a list, its title is the last one.
    [...document.querySelectorAll<HTMLElement>("[data-title]")].at(-1)?.focus();
  });
}
