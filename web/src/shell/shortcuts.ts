import { onScopeDispose, shallowReactive } from "vue";

export interface Shortcut {
  /** "mod" is Ctrl, or ⌘ on a Mac. Several keys without "mod" are pressed one after the other. */
  keys: readonly string[];
  description: () => string;
  run: () => void;
}

/** What works right now, for the list of shortcuts. */
export const activeShortcuts = shallowReactive<Shortcut[]>([]);

/** Adds shortcuts for as long as the component exists. */
export function useShortcuts(shortcuts: Shortcut[]): void {
  activeShortcuts.push(...shortcuts);
  onScopeDispose(() => {
    for (const shortcut of shortcuts)
      activeShortcuts.splice(activeShortcuts.indexOf(shortcut), 1);
  });
}

export const isSingleKey = ({ keys }: Pick<Shortcut, "keys">): boolean =>
  keys[0] !== "mod";

type Key = Pick<KeyboardEvent, "key" | "code">;

/** The letter that is printed on the key. Greek or Cyrillic keys count by their position. */
export function pressed({ key, code }: Key): string {
  if (key.length !== 1) return key;
  if (/^[\p{L}]$/u.test(key) && !/^[a-z]$/i.test(key))
    return /^Key([A-Z])$/.exec(code)?.[1] ?? key;
  return key.toUpperCase();
}

const isMac = () => navigator.userAgent.includes("Macintosh");

// Here a letter is text, or it searches in a list. In a dialog the page behind it must not react.
const keepsKeys =
  "input:not([type=radio], [type=checkbox]), textarea, select, [contenteditable], [role=menu], [role=listbox], [role=combobox]";

const sequenceTimeout = 1500;

/** Runs shortcuts. "enabled" tells whether those without Ctrl are switched on. */
export function handleShortcuts(enabled: () => boolean): () => void {
  let before: { key: string; at: number } | undefined;

  const listener = (event: KeyboardEvent) => {
    if (event.defaultPrevented || event.isComposing || event.repeat) return;
    // Alt with a letter belongs to the menus of the browser. With another key it can be AltGr and part of "?".
    const menu = event.altKey && /\p{L}/u.test(event.key);
    if (["Shift", "Control", "Alt", "Meta"].includes(event.key)) return;
    const key = pressed(event);
    const previous = before;
    before = undefined;

    const [mod, other] = isMac()
      ? [event.metaKey, event.ctrlKey]
      : [event.ctrlKey, event.metaKey];
    let found: Shortcut | undefined;
    if (mod && !other && !event.altKey && !event.shiftKey) {
      found = activeShortcuts.find(
        ({ keys }) => keys[0] === "mod" && keys[1] === key,
      );
      // It would send the form behind the dialog.
      if (key === "Enter" && isInDialog(event.target)) return;
    } else if (!mod && !other && !menu && enabled() && !keeps(event.target)) {
      const single = activeShortcuts.filter(isSingleKey);
      if (previous && event.timeStamp - previous.at < sequenceTimeout)
        found = single.find(
          ({ keys }) => keys[0] === previous.key && keys[1] === key,
        );
      found ??= single.find(({ keys }) => keys.length === 1 && keys[0] === key);
      if (!found && single.some(({ keys }) => keys[0] === key))
        before = { key, at: event.timeStamp };
    }
    if (!found) return;
    event.preventDefault();
    found.run();
  };

  addEventListener("keydown", listener);
  return () => {
    removeEventListener("keydown", listener);
  };
}

function isInDialog(target: EventTarget | null): boolean {
  return (
    (target instanceof Element && target.closest("[role=dialog]") !== null) ||
    // The page has the focus if the button that was pressed is disabled now.
    document.querySelector("[role=dialog][data-state=open]") !== null
  );
}

function keeps(target: EventTarget | null): boolean {
  return (
    isInDialog(target) ||
    (target instanceof Element && target.closest(keepsKeys) !== null)
  );
}
