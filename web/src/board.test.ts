import { describe, expect, it } from "vitest";
import type { Card } from "./api";
import { dayPassed, formatDue, isOverdue, localDay } from "./dates";
import { completedByMove, directDecision, groupByContext, needsAnswers } from "./moves";

const card = (over: Partial<Card>): Card => ({
  id: "1",
  content: "x",
  due_at: null,
  due_all_day: false,
  read_only: false,
  waiting_since: null,
  waiting_expected_at: null,
  comments: 0,
  tags: [],
  cover: null,
  ...over,
});

const tbilisi = "Asia/Tbilisi"; // UTC+4

describe("dates in the user's timezone", () => {
  it("takes the day in the user's timezone, not the browser's", () => {
    expect(localDay(new Date("2026-12-24T20:30:00Z"), tbilisi)).toBe("2026-12-25");
    expect(localDay(new Date("2026-12-24T20:30:00Z"), "UTC")).toBe("2026-12-24");
  });

  it("formats a due date with its time unless all day", () => {
    const now = new Date("2026-12-16T12:00:00Z");
    expect(formatDue(card({ due_at: "2026-12-25T10:30:00Z" }), "en", tbilisi, now)).toBe("Dec 25, 14:30");
    expect(formatDue(card({ due_at: "2026-12-24T20:00:00Z", due_all_day: true }), "en", tbilisi, now)).toBe("Dec 25");
    expect(formatDue(card({ due_at: "2027-01-05T08:00:00Z", due_all_day: true }), "en", tbilisi, now)).toContain("2027");
  });

  it("marks a timed item overdue at once, an all-day one from the next local day", () => {
    const now = new Date("2026-12-25T21:00:00Z"); // 01:00 on Dec 26 in Tbilisi
    expect(isOverdue(card({ due_at: "2026-12-25T20:59:00Z" }), tbilisi, now)).toBe(true);
    expect(isOverdue(card({ due_at: "2026-12-25T21:30:00Z" }), tbilisi, now)).toBe(false);
    expect(isOverdue(card({ due_at: "2026-12-24T20:00:00Z", due_all_day: true }), tbilisi, now)).toBe(true); // Dec 25
    expect(isOverdue(card({ due_at: "2026-12-25T20:00:00Z", due_all_day: true }), tbilisi, now)).toBe(false); // Dec 26
    expect(isOverdue(card({ due_at: "2026-12-20T10:00:00Z", read_only: true }), tbilisi, now)).toBe(false);
  });

  it("tells when the expected day of a waiting item has passed", () => {
    const now = new Date("2026-12-25T21:00:00Z");
    expect(dayPassed("2026-12-24T20:00:00Z", tbilisi, now)).toBe(true);
    expect(dayPassed("2026-12-25T20:00:00Z", tbilisi, now)).toBe(false);
    expect(dayPassed(null, tbilisi, now)).toBe(false);
  });
});

describe("moves", () => {
  it("asks questions only where the list needs answers", () => {
    expect(["next", "waiting", "calendar", "projects"].every((c) => needsAnswers(c as never))).toBe(true);
    expect(["inbox", "someday", "notes", "trash"].some((c) => needsAnswers(c as never))).toBe(false);
  });

  it("moves to the lists without questions", () => {
    expect(directDecision("notes")).toEqual({ type: "note" });
    expect(directDecision("inbox")).toEqual({ type: "inbox" });
    expect(directDecision("trash")).toEqual({ type: "trash" });
  });

  it("completes in place only what can be done in place", () => {
    expect(completedByMove("inbox")).toBe(true);
    expect(completedByMove("next")).toBe(false);
    expect(completedByMove("calendar")).toBe(false);
  });

  it("groups next actions by context in the server's order", () => {
    const groups = groupByContext([
      card({ id: "1", context_name: "Home" }),
      card({ id: "2", context_name: "Home" }),
      card({ id: "3", context_name: "Calls" }),
    ]);
    expect(groups.map((g) => [g.name, g.cards.map((c) => c.id)])).toEqual([
      ["Home", ["1", "2"]],
      ["Calls", ["3"]],
    ]);
  });
});
