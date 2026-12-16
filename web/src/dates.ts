// Dates are shown and compared in the user's timezone, not the browser's: the bot
// and the reminders live there.

import type { Card } from "./api";
import type { Locale } from "./i18n";

// localDay is the date in tz as "YYYY-MM-DD", which sorts and compares as text.
export function localDay(at: Date, tz: string): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit" }).format(at);
}

// formatDay is a short date, with the year only when it is not the current one.
export function formatDay(at: Date, locale: Locale, tz: string, now: Date): string {
  const sameYear = localDay(at, tz).slice(0, 4) === localDay(now, tz).slice(0, 4);
  return new Intl.DateTimeFormat(locale, {
    timeZone: tz,
    day: "numeric",
    month: "short",
    year: sameYear ? undefined : "numeric",
  }).format(at);
}

export function formatTime(at: Date, locale: Locale, tz: string): string {
  return new Intl.DateTimeFormat(locale, { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(at);
}

// formatDue is a calendar card's day, and its time unless it is all day.
export function formatDue(card: Card, locale: Locale, tz: string, now: Date): string {
  if (!card.due_at) return "";
  const at = new Date(card.due_at);
  const day = formatDay(at, locale, tz, now);
  return card.due_all_day ? day : `${day}, ${formatTime(at, locale, tz)}`;
}

// isOverdue: a timed item once its moment passed, an all-day one from the next day.
// An event of the user's Google calendar needs no action, so it is never overdue.
export function isOverdue(card: Card, tz: string, now: Date): boolean {
  if (!card.due_at || card.read_only) return false;
  const at = new Date(card.due_at);
  return card.due_all_day ? localDay(at, tz) < localDay(now, tz) : at < now;
}

// dayPassed: the expected day of a waiting item is over.
export function dayPassed(iso: string | null, tz: string, now: Date): boolean {
  return iso !== null && localDay(new Date(iso), tz) < localDay(now, tz);
}
