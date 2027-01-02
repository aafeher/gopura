const returnTo = "return-to";

/** Remembers the current page of this tab, or a place in it, so that the person comes back to it after the sign-in. */
export function rememberPage(hash = location.hash): void {
  try {
    sessionStorage.setItem(returnTo, new URL(hash, location.href).href);
  } catch {
    // The person starts at the home page.
  }
}

export function forgetPage(): void {
  try {
    sessionStorage.removeItem(returnTo);
  } catch {
    // Nothing was remembered either.
  }
}

/** The sign-in ends at the home page. From there this goes back to the remembered page, before the router looks. */
export function returnToPage(): void {
  if (location.pathname !== "/") {
    // Whoever turned back on the way to the sign-in is here already, and the home page is the home page again.
    if (location.pathname !== "/sign-in-failed") forgetPage();
    return;
  }
  try {
    const page = sessionStorage.getItem(returnTo);
    forgetPage();
    // The browser refuses the address of another host.
    if (page) history.replaceState(null, "", page);
  } catch {
    // The home page is good enough.
  }
}

const draftOfTab = "draft";

/** Keeps a text over a sign-in, for the same person and the same place. Returns whether that worked. */
export function keepDraft(place: string, text: string): boolean {
  try {
    sessionStorage.setItem(draftOfTab, JSON.stringify([place, text]));
    return true;
  } catch {
    return false;
  }
}

/** Returns the text that was kept for this place, and forgets it. */
export function takeDraft(place: string): string {
  try {
    const [of, text] = JSON.parse(
      sessionStorage.getItem(draftOfTab) ?? "[]",
    ) as string[];
    if (of !== place) return "";
    forgetDraft();
    return text ?? "";
  } catch {
    return "";
  }
}

export function forgetDraft(): void {
  try {
    sessionStorage.removeItem(draftOfTab);
  } catch {
    // Nothing was kept either.
  }
}

const taskOfTab = "task";

/** Remembers that this tab has begun a task, so that no link from elsewhere can claim that one is done. */
export function rememberTask(task: string): void {
  try {
    sessionStorage.setItem(taskOfTab, task);
  } catch {
    // The person sees no message afterwards.
  }
}

/** Returns the task that this tab has begun, and forgets it. */
export function takeTask(): string | null {
  try {
    const task = sessionStorage.getItem(taskOfTab);
    sessionStorage.removeItem(taskOfTab);
    return task;
  } catch {
    return null;
  }
}

/** What the browser remembers. It can forbid that, and then the choice lasts as long as the page. */
export function remembered(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function remember(key: string, value: string | null): void {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // Nothing is lost that the person could not choose again.
  }
}
