import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { effectScope } from "vue";

import {
  activeShortcuts,
  handleShortcuts,
  pressed,
  useShortcuts,
} from "./shortcuts";

class FakeElement extends EventTarget {
  constructor(readonly typing: boolean) {
    super();
  }
  closest() {
    return this.typing ? this : null;
  }
}

let page: EventTarget;
let enabled = true;
let dialog = false;
let scope = effectScope();
let stop: () => void;
const ran: string[] = [];

function start(userAgent: string) {
  page = new EventTarget();
  vi.stubGlobal("addEventListener", page.addEventListener.bind(page));
  vi.stubGlobal("removeEventListener", page.removeEventListener.bind(page));
  vi.stubGlobal("navigator", { userAgent });
  vi.stubGlobal("Element", FakeElement);
  vi.stubGlobal("document", { querySelector: () => (dialog ? {} : null) });
  scope = effectScope();
  scope.run(() => {
    useShortcuts(
      [["mod", "K"], ["?"], ["G", "H"], ["H"]].map((keys) => ({
        keys,
        description: () => "",
        run: () => ran.push(keys.join(" ")),
      })),
    );
  });
  stop = handleShortcuts(() => enabled);
}

beforeEach(() => {
  ran.length = 0;
  enabled = true;
  dialog = false;
  start("Linux");
});
afterEach(() => {
  stop();
  scope.stop();
  vi.unstubAllGlobals();
});

interface Press extends Partial<KeyboardEventInit> {
  at?: number;
  typing?: boolean;
}

function press(key: string, { at = 0, typing = false, ...more }: Press = {}) {
  const event = new Event("keydown", { cancelable: true });
  const values = {
    key,
    code: "",
    timeStamp: at,
    target: new FakeElement(typing),
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    ...more,
  };
  for (const [name, value] of Object.entries(values))
    Object.defineProperty(event, name, { value });
  page.dispatchEvent(event);
  return event.defaultPrevented;
}

test("a single key does nothing while typing", () => {
  expect(press("?", { typing: true })).toBe(false);
  press("g", { typing: true });
  press("h", { typing: true });
  expect(ran).toEqual([]);
});

test("the page behind a dialog does nothing, wherever the focus is", () => {
  dialog = true;
  expect(press("h")).toBe(false);
  expect(ran).toEqual([]);
});

test("a single key does nothing if it is switched off", () => {
  enabled = false;
  press("?");
  press("g");
  press("h");
  expect(ran).toEqual([]);
  press("k", { ctrlKey: true });
  expect(ran).toEqual(["mod K"]);
});

test("the shortcuts of the browser stay untouched", () => {
  expect(press("h", { ctrlKey: true })).toBe(false);
  expect(press("h", { metaKey: true })).toBe(false);
  expect(press("K", { ctrlKey: true, shiftKey: true })).toBe(false);
  expect(press("k", { ctrlKey: true, altKey: true })).toBe(false);
  expect(ran).toEqual([]);
});

test("Alt with a letter opens menus of the browser", () => {
  press("g");
  expect(press("h", { altKey: true, at: 100 })).toBe(false);
  expect(ran).toEqual([]);
});

test("a held key and a character in the making do nothing", () => {
  press("?", { repeat: true });
  press("?", { isComposing: true });
  expect(ran).toEqual([]);
});

test("Ctrl K works also while typing", () => {
  expect(press("k", { ctrlKey: true, typing: true })).toBe(true);
  expect(ran).toEqual(["mod K"]);
});

test("on a Mac it is ⌘ K, because Ctrl K edits text there", () => {
  stop();
  scope.stop();
  start("Macintosh");
  press("k", { ctrlKey: true });
  expect(ran).toEqual([]);
  press("k", { metaKey: true });
  expect(ran).toEqual(["mod K"]);
});

test("two keys one after the other", () => {
  press("g");
  press("h", { at: 1000 });
  expect(ran).toEqual(["G H"]);
  press("h", { at: 1100 });
  expect(ran).toEqual(["G H", "H"]);
});

test("a sequence ends after a while or with another key", () => {
  press("g");
  press("h", { at: 2000 });
  expect(ran).toEqual(["H"]);
  press("g", { at: 3000 });
  press("x", { at: 3100 });
  press("h", { at: 3200 });
  expect(ran).toEqual(["H", "H"]);
});

test("a question mark typed with AltGr or Shift", () => {
  press("?", { shiftKey: true });
  press("?", { ctrlKey: false, altKey: true });
  expect(ran).toEqual(["?", "?"]);
});

test.each([
  ["h", "KeyH", "H"],
  ["η", "KeyH", "H"],
  ["р", "KeyH", "H"],
  // The printed letter counts: this is the key right of Tab on a French keyboard.
  ["a", "KeyQ", "A"],
  ["?", "Comma", "?"],
  ["é", "Digit2", "é"],
  ["Enter", "Enter", "Enter"],
])("%s on %s is %s", (key, code, expected) => {
  expect(pressed({ key, code })).toBe(expected);
});

test("shortcuts of a closed screen are gone", () => {
  scope.stop();
  expect(activeShortcuts).toEqual([]);
});
