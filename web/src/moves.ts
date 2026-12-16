import type { Card, Decision, ListName } from "./api";

// Column is a place a card can be dropped on: a list, the projects, or the trash.
export type Column = ListName | "projects" | "trash";

// The board's columns, left to right.
export const columns: Column[] = ["inbox", "next", "waiting", "calendar", "projects", "someday", "notes"];

// needsAnswers: moving there asks a question first (which context, whom, when, the project).
export function needsAnswers(target: Column): target is "next" | "waiting" | "calendar" | "projects" {
  return target === "next" || target === "waiting" || target === "calendar" || target === "projects";
}

// directDecision is the move to a column that needs no answers.
export function directDecision(target: "inbox" | "someday" | "notes" | "trash"): Decision {
  const types = { inbox: "inbox", someday: "someday", notes: "note", trash: "trash" } as const;
  return { type: types[target] };
}

// completedByMove: done in the Inbox, Someday or Notes is a decision ("done now");
// next actions, waiting-for and calendar items are completed in place.
export function completedByMove(list: ListName): boolean {
  return list === "inbox" || list === "someday" || list === "notes";
}

export interface ContextGroup {
  name: string;
  cards: Card[];
}

// groupByContext keeps the server's order: next actions come sorted by context.
export function groupByContext(cards: Card[]): ContextGroup[] {
  const groups: ContextGroup[] = [];
  for (const card of cards) {
    const name = card.context_name ?? "";
    const last = groups[groups.length - 1];
    if (last && last.name === name) last.cards.push(card);
    else groups.push({ name, cards: [card] });
  }
  return groups;
}
