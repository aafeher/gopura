import { language } from "./index";

/** A point in time from the API, in the time zone of the browser: "Mar 5, 2027, 2:30 PM". */
export function formatTime(time: string): string {
  return new Intl.DateTimeFormat(language(), {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(new Date(time));
}

/** The same with seconds, for something that somebody has just done. */
export function formatMoment(time: string): string {
  return new Intl.DateTimeFormat(language(), {
    dateStyle: "medium",
    timeStyle: "medium",
  }).format(new Date(time));
}

/** The day of a point in time, in the time zone of the browser. */
export function formatDate(time: string): string {
  return new Intl.DateTimeFormat(language(), { dateStyle: "medium" }).format(
    new Date(time),
  );
}

/** A calendar day from the API ("2027-03-05"). It is the same day in every time zone. */
export function formatDay(day: string): string {
  return new Intl.DateTimeFormat(language(), {
    dateStyle: "medium",
    timeZone: "UTC",
  }).format(new Date(`${day}T00:00:00Z`));
}

/** Whether the calendar has this day. */
export function isDay(value: string): boolean {
  const day = new Date(`${value}T00:00:00Z`);
  return (
    !Number.isNaN(day.getTime()) && day.toISOString().slice(0, 10) === value
  );
}

export function formatNumber(value: number): string {
  return new Intl.NumberFormat(language()).format(value);
}

/** "a, b, and c" */
export function formatList(items: string[]): string {
  return new Intl.ListFormat(language()).format(items);
}

/** The name of a language in the current one: "Hungarian". */
export function languageName(tag: string): string {
  try {
    return (
      new Intl.DisplayNames(language(), { type: "language" }).of(tag) ?? tag
    );
  } catch {
    return tag; // The API accepts tags that the browser does not.
  }
}

/** For sort(textOrder()): the alphabet of the current language, and "2" before "10". */
export function textOrder(): (a: string, b: string) => number {
  return new Intl.Collator(language(), { numeric: true }).compare;
}
