const returnTo = "return-to";

/** Remembers the current page of this tab, so that the person comes back to it after the sign-in. */
export function rememberPage(): void {
  try {
    sessionStorage.setItem(returnTo, location.href);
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
  if (location.pathname !== "/") return;
  try {
    const page = sessionStorage.getItem(returnTo);
    forgetPage();
    // The browser refuses the address of another host.
    if (page) history.replaceState(null, "", page);
  } catch {
    // The home page is good enough.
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
