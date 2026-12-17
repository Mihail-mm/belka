import { describe, expect, it } from "vitest";
import { fromQuery, isFiltered, noFilters, period, toQuery } from "./filters";

describe("filters in the query string", () => {
  it("round-trips every field", () => {
    const f = {
      timeBy: "due" as const,
      from: "2026-12-01",
      to: "2026-12-31",
      sources: ["media", "forwarded"],
      contexts: ["c1"],
      projects: ["p1", "p2"],
      tags: ["work"],
      props: ["area:Work", "link:https://x"],
      q: "milk",
      has: ["comments"],
    };
    expect(fromQuery(toQuery(f))).toEqual(f);
  });

  it("is empty without filters, and created alone does not filter", () => {
    expect(toQuery(noFilters)).toBe("");
    expect(isFiltered(noFilters)).toBe(false);
    expect(isFiltered({ ...noFilters, timeBy: "due" })).toBe(true);
    expect(isFiltered({ ...noFilters, q: "  " })).toBe(false);
  });

  it("ignores what it does not know", () => {
    expect(fromQuery("tgWebAppStartParam=x")).toEqual(noFilters);
  });
});

describe("period", () => {
  // Wednesday 2026-12-16 23:30 UTC is already Thursday the 17th in Tbilisi.
  const now = new Date("2026-12-16T23:30:00Z");
  it("is counted in the user's timezone", () => {
    expect(period("today", now, "Asia/Tbilisi")).toEqual({ from: "2026-12-17", to: "2026-12-17" });
    expect(period("today", now, "UTC")).toEqual({ from: "2026-12-16", to: "2026-12-16" });
  });
  it("runs Monday to Sunday and over the whole month", () => {
    expect(period("week", now, "Asia/Tbilisi")).toEqual({ from: "2026-12-14", to: "2026-12-20" });
    expect(period("month", now, "Asia/Tbilisi")).toEqual({ from: "2026-12-01", to: "2026-12-31" });
    expect(period("month", new Date("2027-02-10T12:00:00Z"), "UTC")).toEqual({ from: "2027-02-01", to: "2027-02-28" });
  });
});
