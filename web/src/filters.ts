// The board's filters, kept in the page's query string so a filtered board survives
// a reload; the same names are what GET /board reads.

import { localDay } from "./dates";

export interface Filters {
  timeBy: "created" | "due";
  from: string; // "YYYY-MM-DD", empty: open
  to: string; // inclusive
  sources: string[];
  contexts: string[];
  projects: string[];
  tags: string[];
  props: string[]; // "key:value"
  q: string;
  has: string[]; // "media", "comments"
}

export const noFilters: Filters = {
  timeBy: "created",
  from: "",
  to: "",
  sources: [],
  contexts: [],
  projects: [],
  tags: [],
  props: [],
  q: "",
  has: [],
};

export function toQuery(f: Filters): string {
  const p = new URLSearchParams();
  // "due" alone still filters: it keeps only the cards that have a due date.
  if (f.from || f.to || f.timeBy === "due") p.set("time_by", f.timeBy);
  if (f.from) p.set("from", f.from);
  if (f.to) p.set("to", f.to);
  const lists = { source: f.sources, context: f.contexts, project: f.projects, tag: f.tags, has: f.has };
  for (const [name, values] of Object.entries(lists)) if (values.length > 0) p.set(name, values.join(","));
  for (const prop of f.props) p.append("prop", prop);
  if (f.q.trim()) p.set("q", f.q.trim());
  return p.toString();
}

export function fromQuery(search: string): Filters {
  const p = new URLSearchParams(search);
  const list = (name: string) => (p.get(name) ? p.get(name)!.split(",") : []);
  return {
    timeBy: p.get("time_by") === "due" ? "due" : "created",
    from: p.get("from") ?? "",
    to: p.get("to") ?? "",
    sources: list("source"),
    contexts: list("context"),
    projects: list("project"),
    tags: list("tag"),
    props: p.getAll("prop"),
    q: p.get("q") ?? "",
    has: list("has"),
  };
}

export const isFiltered = (f: Filters) => toQuery(f) !== "";

// period is today, this week (Monday to Sunday) or this month in the user's timezone.
export function period(preset: "today" | "week" | "month", now: Date, tz: string): { from: string; to: string } {
  const today = localDay(now, tz);
  if (preset === "today") return { from: today, to: today };
  const d = new Date(`${today}T00:00:00Z`);
  const iso = (x: Date) => x.toISOString().slice(0, 10);
  if (preset === "week") {
    const monday = new Date(d);
    monday.setUTCDate(d.getUTCDate() - ((d.getUTCDay() + 6) % 7));
    const sunday = new Date(monday);
    sunday.setUTCDate(monday.getUTCDate() + 6);
    return { from: iso(monday), to: iso(sunday) };
  }
  const last = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0));
  return { from: `${today.slice(0, 8)}01`, to: iso(last) };
}
