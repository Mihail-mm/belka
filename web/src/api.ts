// The board's HTTP API (docs/design/api.md, "Board").

export type Recurrence = "daily" | "weekly" | "monthly";

export type ListName = "inbox" | "next" | "waiting" | "calendar" | "someday" | "notes";

export interface Media {
  kind: "photo" | "video";
  url: string;
  thumb_url: string | null;
}

export interface Card {
  id: string;
  content: string;
  context_name?: string;
  project_title?: string;
  due_at: string | null;
  due_all_day: boolean;
  recurrence?: Recurrence;
  read_only: boolean;
  meeting_url?: string; // the video call of the Google event the card was pulled from
  waiting_for?: string;
  waiting_since: string | null;
  waiting_expected_at: string | null;
  comments: number;
  tags: string[];
  cover: Media | null;
  trashed_at?: string; // only in the trash
}

export interface Project {
  id: string;
  title: string;
  next_actions: number;
}

export interface Context {
  id: string;
  name: string;
}

export interface Board {
  lists: Record<ListName, { cards: Card[]; more: boolean }>;
  projects: Project[];
  contexts: Context[];
  tags: string[]; // every tag the user has used
  properties: Record<string, string[]>; // every property key with its values
}

export interface Item {
  id: string;
  list: ListName | "trash";
  content: string;
  description: string; // the user's own details beside the title
  done: boolean;
  forward_from: string;
  forward_url: string;
  // What the Google event the item was pulled from says; empty for other items.
  meeting_url: string;
  location: string;
  google_description: string;
  media: Media[];
  comments: Comment[];
  tags: string[];
  properties: Property[];
}

export interface Property {
  key: string;
  value: string;
}

export interface Comment {
  id: string;
  body: string;
  created_at: string;
  edited_at: string | null;
}

export interface Me {
  locale: "ru" | "en";
  timezone: string;
  google_calendar: boolean; // the server syncs with Google Calendar
}

// Decision is where a card goes; days and times are the user's local ones.
export type Decision =
  | { type: "inbox" | "trash" | "note" | "someday" | "done_now" }
  | { type: "next"; context_id: string }
  | { type: "waiting"; waiting_for: string; expected_on?: string }
  | { type: "calendar"; due_on: string; due_time?: string; recurrence?: Recurrence }
  | { type: "project"; outcome: string; plan: string; first_step: { content: string; context_id: string } };

// ApiError carries the stable code of an RFC 9457 problem.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

const tokenKey = "belka.token";

export const session = {
  token: (): string | null => localStorage.getItem(tokenKey),
  save: (token: string) => localStorage.setItem(tokenKey, token),
  clear: () => localStorage.removeItem(tokenKey),
};

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  const token = session.token();
  if (token) headers.Authorization = `Bearer ${token}`;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const resp = await fetch(`/api/v1${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!resp.ok) {
    const problem = await resp.json().catch(() => ({ code: "internal", title: resp.statusText }));
    throw new ApiError(resp.status, problem.code, problem.title);
  }
  return resp.status === 204 ? (undefined as T) : resp.json();
}

export const api = {
  config: () => call<{ bot_username: string }>("GET", "/config"),
  signInWebApp: (initData: string) => call<{ token: string }>("POST", "/auth/webapp", { init_data: initData }),
  signInWidget: (user: Record<string, unknown>) => call<{ token: string }>("POST", "/auth/widget", user),
  signOut: () => call<void>("POST", "/auth/logout"),
  me: () => call<Me>("GET", "/me"),
  board: (query: string) => call<Board>("GET", query ? `/board?${query}` : "/board"),
  item: (id: string) => call<Item>("GET", `/items/${id}`),
  add: (content: string) => call<{ id: string }>("POST", "/items", { content }),
  setRecurrence: (id: string, recurrence: Recurrence | "") => call<void>("PUT", `/items/${id}/recurrence`, { recurrence }),
  setText: (id: string, content: string, description: string) =>
    call<void>("PUT", `/items/${id}/text`, { content, description }),
  trash: (page: number) => call<{ cards: Card[]; more: boolean }>("GET", `/trash?page=${page}`),
  restore: (id: string) => call<void>("POST", `/items/${id}/restore`),
  deleteForever: (id: string) => call<void>("DELETE", `/items/${id}`),
  complete: (id: string) => call<void>("POST", `/items/${id}/complete`),
  move: (id: string, decision: Decision) => call<void>("POST", `/items/${id}/move`, { decision }),
  sendMedia: (id: string) => call<void>("POST", `/items/${id}/send-media`),
  addComment: (itemId: string, body: string) => call<Comment>("POST", `/items/${itemId}/comments`, { body }),
  editComment: (id: string, body: string) => call<Comment>("PATCH", `/comments/${id}`, { body }),
  deleteComment: (id: string) => call<void>("DELETE", `/comments/${id}`),
  setTags: (id: string, tags: string[]) => call<{ tags: string[] }>("PUT", `/items/${id}/tags`, { tags }),
  setProperties: (id: string, properties: Property[]) =>
    call<{ properties: Property[] }>("PUT", `/items/${id}/properties`, { properties }),
  syncCalendar: () => call<void>("POST", "/calendar/sync"),
};
