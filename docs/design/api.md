# API design (DRAFT v0.1)

> Two inbound interfaces call the **same application services**: the Telegram bot and the HTTP API (for the web board).
> Designing the HTTP API early fixed the use-case boundary, so the bot does not grow logic of its own.
> Served today: `/healthz`, `/readyz` and the board's endpoints (§3 "Board"); the other sections are the draft.

## 1. Use cases → interfaces

| Use case (application service) | Telegram bot | HTTP API |
|--------------------------------|--------------|----------|
| Register / sign in | `/start` | `POST /auth/telegram` |
| Change language, timezone | `/settings` | `PATCH /me` |
| Change ritual times | `/settings` | `PATCH /me/settings` |
| Capture text | any text message | `POST /items` |
| Capture voice | any voice message | `POST /items/voice` |
| Next inbox item to clarify | `/inbox` | `GET /items?list=inbox&limit=1` |
| Clarify / move item | inline buttons | `POST /items/{id}/clarify` |
| Complete / reopen | inline buttons | `POST /items/{id}/complete`, `/reopen` |
| Browse lists | `/next`, `/waiting`, `/calendar`, `/someday`, `/notes` | `GET /items?list=…` |
| Projects | `/projects` | `/projects…` |
| Contexts | `/contexts` | `/contexts…` |
| Weekly review | `/review` + scheduled nudge | `GET /reviews/weekly`, `POST /reviews/weekly/complete` |

## 2. HTTP API conventions

| Topic | Convention |
|-------|------------|
| Base path | `/api/v1` |
| Format | JSON, `snake_case` fields, timestamps RFC 3339 in UTC |
| Auth | Telegram Mini App `initData` or Telegram Login Widget → server verifies the hash with the bot token (data older than 24 h is refused) → **bearer token** (`Authorization: Bearer`), 30 days, its SHA-256 kept in `web_sessions`. Not a cookie: in Telegram Web the Mini App runs in a third-party iframe, where cookies are blocked. Only users who pressed Start in the bot sign in (`403 start_bot_first`) |
| Tenancy | User is taken from the session only; IDs from other users return `404`, never `403` (no existence leaks) |
| Errors | RFC 9457 `application/problem+json` with a stable `code` (e.g. `context_required`, `context_in_use`) and a localized `title` |
| Pagination | Cursor (keyset on `created_at, id`): `?limit=50&cursor=…` → `{ "data": [...], "next_cursor": "…" }` |
| Validation | Invalid input → `422` with `errors[]` per field; state conflicts → `409` |
| Spec | OpenAPI 3.1 file `backend/api/openapi.yaml`, server stubs generated with `oapi-codegen` **[RESEARCH]** |

## 3. Endpoints

### Ops (MVP)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/healthz` | Liveness: process is up. Does **not** touch the DB (would wake a scaled-to-zero DB) |
| GET | `/readyz` | Readiness: bot loop and scheduler started |

### Board (served)

| Method | Path | Body | Response |
|--------|------|------|----------|
| POST | `/api/v1/auth/webapp` | `{ init_data }` — `Telegram.WebApp.initData` | `{ token }` |
| POST | `/api/v1/auth/widget` | the Login Widget's user fields as they are | `{ token }` |
| POST | `/api/v1/auth/logout` | — | `204` |
| GET | `/api/v1/config` | — (no sign-in) | `{ bot_username }` for the Login Widget |
| GET | `/api/v1/me` | — | `{ locale, timezone, google_calendar }`; `google_calendar`: the server syncs with Google Calendar |
| GET | `/api/v1/board` | filter, all optional: `time_by=created\|due`, `from`, `to` (`YYYY-MM-DD` in the user's timezone, `to` inclusive; `due` is a calendar date or a waiting item's expected day, items without one are left out), `source=text,voice,media,google,forwarded`, `context=<id>,…`, `project=<id>,…`, `tag=a,b` (all of them), `prop=key:value` (repeated, all of them), `q` (in the text or a comment), `has=media,comments`; `422 invalid_filter` | `{ lists: { inbox, next, waiting, calendar, someday, notes: { cards: Card[], more } }, projects, contexts, tags, properties }`, at most 300 cards a column; `tags` are all the user's tags, `properties` each key used with its values (`{ key: [values] }`) |
| GET | `/api/v1/items/{id}` | — | `{ id, list, content, description, done, forward_from, forward_url, meeting_url, location, google_description, media: Media[], comments: Comment[], tags: string[], properties: Property[] }`, comments oldest first; `description` is the user's own; `meeting_url` (the video call), `location` and `google_description` (plain text) come from the Google event the item was pulled from, empty otherwise |
| POST | `/api/v1/items` | `{ content }` | `201 { id }` in the Inbox |
| PUT | `/api/v1/items/{id}/recurrence` | `{ recurrence }`: `daily`, `weekly`, `monthly` or `""` to stop (required, non-null) | `204`; how an open calendar item repeats after completion; `422 invalid_recurrence`, `409 not_open` / `read_only` |
| PUT | `/api/v1/items/{id}/text` | `{ content, description }` | `204`; a new title of a calendar item is pushed to its Google event; `422 empty_content` for an empty title, `409 read_only` for an event of the main Google calendar |
| GET | `/api/v1/trash` | `page` (from 0) | `{ cards: Card[], more }`: 50 trashed cards a page, the latest trashed first, each with `trashed_at`; `422 invalid_page` |
| POST | `/api/v1/items/{id}/restore` | — | `204`; the item goes from the trash back to the Inbox; `409 not_in_trash` |
| DELETE | `/api/v1/items/{id}` | — | `204`; an item in the trash is deleted for good with its comments, tags and media links; `409 not_in_trash`, `409 google_push_pending` while its Google event is still being deleted |
| POST | `/api/v1/items/{id}/complete` | — | `204`; next, waiting and calendar items (others: move `done_now`) |
| POST | `/api/v1/items/{id}/move` | `{ decision }`: `Decision` below plus `{"type":"inbox"}`; days as `expected_on` / `due_on` (`YYYY-MM-DD`), a calendar item's time as `due_time` (`HH:MM`, none = all day), all in the user's timezone; a calendar item may add `recurrence` (`daily`, `weekly`, `monthly`): completing it makes the next occurrence | `204`; `409 not_open` / `read_only` / `context_not_found`, `422 invalid_decision` |
| POST | `/api/v1/items/{id}/send-media` | — | `204`; the bot sends the item's media to the user's chat |
| POST | `/api/v1/items/{id}/comments` | `{ body }` | `201 Comment`; `422 empty_content` |
| PATCH | `/api/v1/comments/{id}` | `{ body }` | `200 Comment` with `edited_at` set |
| DELETE | `/api/v1/comments/{id}` | — | `204` |
| PUT | `/api/v1/items/{id}/tags` | `{ tags }` | `200 { tags }` as stored: lowercase, without `#`, sorted; `422 invalid_tag` unless letters, digits, `_`, `-` |
| PUT | `/api/v1/items/{id}/properties` | `{ properties: Property[] }` | `200 { properties }` sorted by key; `422 invalid_property` for an empty or repeated key |
| POST | `/api/v1/calendar/sync` | — | `204` after the user's Google calendars were read into Belka; `409 google_not_connected` without a working connection, `404 google_off` if the server has no Google Calendar |
| GET | `/api/v1/media/{user}/{item}/{n}?exp&sig[&thumb=1]` | — (signed link, 1 h) | the file from Telegram; `Range` passes through; `413 file_too_large` over the Bot API's 20 MB |

`Card`: `{ id, content, context_name?, project_title?, due_at, due_all_day, read_only, meeting_url?, waiting_for?, waiting_since, waiting_expected_at, comments, tags, cover: Media | null }`; `comments` is how many the item has; `tags` are its tags; `meeting_url` is the video call of the Google event the card was pulled from.
`Property`: `{ key, value }`. Tags also come from the text: a `#word` in a message to the bot, a caption or a card added on the board tags the item.
`Comment`: `{ id, body, created_at, edited_at | null }`.
`Media`: `{ kind: "photo" | "video", url, thumb_url | null }` — signed links, because `<img>` and `<video>` cannot send the bearer token.

### Auth & profile

| Method | Path | Body / query | Response |
|--------|------|--------------|----------|
| POST | `/auth/telegram` | Telegram Login Widget payload | `204` + cookie; creates the user on first login |
| POST | `/auth/logout` | — | `204` |
| GET | `/me` | — | `User` |
| PATCH | `/me` | `{ locale?, timezone? }` | `User` |
| DELETE | `/me` | — | `204`; deletes the account and all data |
| GET | `/me/settings` | — | `Settings` |
| PATCH | `/me/settings` | `{ daily_review_enabled?, daily_review_time?, weekly_review_enabled?, weekly_review_dow?, weekly_review_time? }` | `Settings`; ritual reminders are rescheduled immediately |

### Items

| Method | Path | Body / query | Response |
|--------|------|--------------|----------|
| POST | `/items` | `{ content }` | `201 Item` in `inbox` |
| POST | `/items/voice` | `multipart/form-data: audio` | `202 Item` with `transcription: "pending"` |
| GET | `/items` | `list` (required), `context_id?`, `project_id?`, `completed?` (default `false`), `limit?`, `cursor?` | `Page<Item>`; `inbox` sorted oldest first, `calendar` by `due_at` |
| GET | `/items/{id}` | — | `Item` |
| PATCH | `/items/{id}` | `{ content?, context_id?, due_at?, due_all_day?, waiting_for?, waiting_expected_at? }` — fields of the current list only | `Item` |
| POST | `/items/{id}/clarify` | `Decision` (below) | `Item` (+ `Project` for `project`) |
| POST | `/items/{id}/complete` | — | `Item` |
| POST | `/items/{id}/reopen` | — | `Item` |
| DELETE | `/items/{id}` | — | `204` |

`Decision` — a discriminated union on `type`, the same type the bot builds from button presses:

```jsonc
{ "type": "trash" }
{ "type": "note" }
{ "type": "someday" }
{ "type": "done_now" }                                   // 2-minute rule
{ "type": "next",     "context_id": "…" }
{ "type": "waiting",  "waiting_for": "Nino", "waiting_expected_at": "2026-12-20T00:00:00Z" }
{ "type": "calendar", "due_at": "2026-12-15T10:00:00Z", "due_all_day": false }
{ "type": "project",  "title": "…", "outcome": "…", "plan": "…",
                      "first_step": { "content": "…", "context_id": "…" } }
```

`project` creates the project, turns the item into its first step (`list = next`, `project_id` set) — all in one transaction.

### Projects

| Method | Path | Body / query | Response |
|--------|------|--------------|----------|
| GET | `/projects` | `status?` (default `active`) | `Project[]` with `next_action_count` |
| POST | `/projects` | `{ title, outcome, plan? }` | `201 Project` |
| GET | `/projects/{id}` | — | `Project` + open `items` |
| PATCH | `/projects/{id}` | `{ title?, outcome?, plan?, status? }` (`active` ↔ `someday`) | `Project` |
| POST | `/projects/{id}/complete` | `{ status: "done" \| "dropped" }` | `Project`; `409 project_has_open_items` if open steps remain |
| DELETE | `/projects/{id}` | — | `204`; deletes the project together with all its steps |

### Contexts

| Method | Path | Body | Response |
|--------|------|------|----------|
| GET | `/contexts` | — | `Context[]` ordered by `position` |
| POST | `/contexts` | `{ name }` | `201 Context`; `409 context_name_taken` |
| PATCH | `/contexts/{id}` | `{ name?, position? }` | `Context` |
| DELETE | `/contexts/{id}` | — | `204`; `409 context_in_use` if open next actions reference it, `409 last_context` for the last one |

### Reviews

| Method | Path | Response |
|--------|------|----------|
| GET | `/reviews/weekly` | `{ inbox_count, projects_without_next_action: Project[], waiting_overdue: Item[], someday: Item[], last_completed_at }` |
| POST | `/reviews/weekly/complete` | `204`; inserts a `reviews` row |

## 4. Resource shapes

```jsonc
// Item
{
  "id": "0193a…", "list": "next", "content": "Call the bank",
  "source": "voice", "transcription": "done",
  "project_id": null, "context_id": "0193b…",
  "due_at": null, "due_all_day": false,
  "waiting_for": null, "waiting_since": null, "waiting_expected_at": null,
  "completed_at": null, "created_at": "…", "updated_at": "…"
}
// User
{ "id": "…", "locale": "ru", "timezone": "Asia/Tbilisi" }
// Settings
{ "daily_review_enabled": true, "daily_review_time": "21:00",
  "weekly_review_enabled": true, "weekly_review_dow": 0, "weekly_review_time": "18:00" }
// Project
{ "id": "…", "title": "…", "outcome": "…", "plan": "…", "status": "active", "completed_at": null }
```

## 5. Telegram bot interface (MVP)

### Commands

| Command | Action |
|---------|--------|
| `/start` | Register (choose language) or greet |
| `/inbox` | Start clarifying, oldest item first, one at a time |
| `/cancel` | Stop clarifying (ends a free-text dialog) |
| `/next` | Next actions grouped by context; buttons: ✓ done |
| `/projects` | Active projects; ⚠ marks projects without a next action |
| `/waiting`, `/calendar` | Browse the list (calendar by date; ⚠ overdue: a calendar item past its due time, a waiting item past its expected day); buttons: ✓ done |
| `/someday`, `/notes` | Browse the list |
| `/board` | The button that opens the web board as a Mini App; the same button is under `/start`, `/help` and every list. Without `BELKA_WEB_URL` the board is off and `/board` says so |
| `/review` | Guided weekly review: Inbox → calendar (overdue and the next 2 weeks) → waiting for → projects → someday/maybe, then the review is recorded |
| `/contexts` | Add / rename / delete contexts |
| `/settings` | Language, timezone, ritual times (daily inbox processing, weekly review: on/off, day, time) |
| `/help` | How to use the bot: capture → sort (`/inbox`) → do (the lists) → look back (rituals, `/review`), with the commands of each step; `/start` points to it |

The command menu (`setMyCommands`) is published at startup in every locale.

Ritual nudges: at the daily time the bot sends the number of Inbox items with a "Process" button (or praise for an empty Inbox); at the weekly time it reminds of the weekly review with a "Start review" button.

Waiting follow-ups: clarifying an item as someone else's asks whom it waits for (reply), then by when the answer is expected: tomorrow, in 3 days, in a week, no date, or another date (reply, `DD.MM`; a typed time is ignored). At 09:00 of that day in the user's timezone the bot asks whether it has come: "✓ Received" completes the item, "+1 day / +3 days / +1 week" moves the expected day to that many days from today and replaces the pending follow-up.

Any other text or voice message = **capture to Inbox**. This is the default, so capture takes zero extra steps. A voice message is transcribed in the background (when an OpenAI key is configured) and the transcript is sent as a reply to it; voice messages over 20 MB (the bot download limit) are refused.

### `callback_data` format (Telegram limit: 64 bytes)

`<verb>:<arg>[:<arg>]` — short verbs. IDs are UUIDs packed as unpadded base64url (22 chars instead of 36), so two fit into one button.

| Example | Meaning |
|---------|---------|
| `lang:ru` | choose language (registration) |
| `q:<question>:<y\|n>:<item>` | clarify: answer a yes/no question about the item. Questions: `a` actionable, `u` useful later, `m` mine, `n` now, `d` fixed date, `s` single step, `t` under 2 minutes, `x` done now |
| `tr:r:<page>:<item>`, `tr:a:<page>:<item>`, `tr:d:<page>:<item>` | `/trash` (a list like the others, `pg:t:<page>`, the latest trashed first): `r` restores the item to the Inbox, `a` asks whether to delete it for good, `d` deletes it; then the page is shown again. An item restored or deleted elsewhere just refreshes the page |
| `rp:<page>:<item>` | `/calendar`: "✕↻ N" stops a repeating item repeating, then the page is shown again |
| `rt:<item>` | clarify: asks for a shorter title of an Inbox item; the rest of its text goes to the description |
| `cx:<context>:<item>` | clarify: choose the context of a next action (or of a project's first step); a context deleted meanwhile asks for the context again, keeping the project's answers |
| `we:<days>:<item>`, `we:o:<item>` | clarify: the waiting item's answer is expected in `<days>` days (`1`, `3`, `7`; `0` no date), or `o` another date (reply). The name typed before is kept in the dialog; if the dialog is gone (`/cancel`, another question) the button asks for the name again, and on an item already sorted it answers "already sorted" |
| `wp:<days>:<item>` | the follow-up's snooze: the answer is expected in `<days>` days (`1`, `3`, `7`) from today; an item no longer waiting answers "already sorted". Its "✓ Received" is `dn:w:0:<item>` |
| `pg:<view>:<page>` | page of a list (offset pages of 10; a keyset cursor does not fit in 64 bytes). Views: `n` next, `w` waiting, `c` calendar, `s` someday, `o` notes, `p` projects |
| `dn:<view>:<page>:<item>` | complete an item of `n`, `w` or `c`, then show the same page again |
| `ro:<item>` | reopen item (planned) |
| `set:ls`, `set:lang[:<locale>]`, `set:tz[:<IANA name>]`, `set:tzx` | `/settings`: show, choose / set the language, choose / set a timezone from the list, type another timezone (reply). Changing the timezone keeps the moment of timed calendar items, the date of all-day ones and the expected day of waiting items (their 09:00 reminders move along); rituals keep their local time |
| `set:dl[:<HH:MM>\|on\|off]`, `set:dlx`, `set:wk[:<HH:MM>\|on\|off]`, `set:wd:<0-6>`, `set:wkx` | `/settings`: the daily inbox processing (`dl`) and the weekly review (`wk`): show, set the hour (turns the ritual on), turn on / off, set the weekday (Sunday = 0), type another time `HH:MM` (reply). The morning (`mn`) and evening (`ev`) agendas take the same verbs as `dl` |
| `gs:<page>` | `/calendar`: read the user's Google calendars now and show the page again |
| `td:v`, `td:s:<item>`, `td:x`, `td:d:<item>` | `/today`: show the day plan, start the timer on an item (stops the running one), stop the timer, complete a planned item |
| `td:P`, `td:p:<page>`, `td:t:<page>:<item>` | choose the day's next actions: `P` in a new message (the morning agenda's button), `p` a page in place, `t` adds a next action to the plan or takes it out |
| `td:L`, `td:l:<skip>`, `td:l:<skip>:<item>:<minutes>` | log the time of the items done today that have none: `L` asks in a new message (the evening agenda's button), `l:<skip>` asks about the next one past the first `skip` (Skip), `l:…:<minutes>` logs 15–180 minutes and asks about the next |
| `ib` | the daily nudge's "Process" button: start clarifying, as `/inbox` |
| `rvs`, `rv:<review>:<step>:<n>`, `rv:<review>:<step>:<n>:<act>:<id>`, `rx:<context>:<project>` | `rvs`: start a review (the weekly nudge's button). `<review>` is the review's ID, chosen when it starts and stored as `reviews.id` when it is finished, once: a repeated or stale button does not record it twice, and every review started separately is recorded. Once it is finished, its `rv` buttons change nothing and show its end: a review may go on in two messages, since a project is shown again after its next step is added. `/review`: show step `i` inbox, `c` calendar (overdue and the next 2 weeks; `n` is its page of 10), `w` waiting, `p` projects, `s` someday, `f` finish at its n-th entry; or act on it: `w…d` received (complete), `p…a` ask for a next step (reply; another reply replaces it), `rx:<context>:<project>` add it in that context: a step once typed is kept, so it is added even if the review was finished meanwhile (then the review's end is shown), once however often the button is pressed (its ID is chosen when the step is asked for), and a context deleted meanwhile asks for the context again; a button of an earlier question about another project answers "already sorted", `p…c` complete the project (`project_has_open_items` while steps are open), `s…a` back to the Inbox, `s…t` trash. Past the last entry a step moves on, so empty lists are skipped |
| `ctx:add`, `ctx:ren:<context>`, `ctx:del:<context>`, `ctx:rm:<context>`, `ctx:ls` | `/contexts`: add, rename, ask to delete, delete (confirmed), back to the list. Names are typed as a reply; at most 20 contexts |

Button answers carry all their state in `callback_data`, so buttons work statelessly and a stale button on an already sorted item is answered with "already sorted". A pressed button's message is edited in place, which removes its buttons.

Free-text answers (who you are waiting for and a typed expected date, the calendar date, project outcome / plan / first step) are stored in `tg_dialog_states.state`, so a restart mid-dialog does not lose progress. Any button press, `/inbox` or `/cancel` ends the dialog.

A free-text question is sent as a new message with `ForceReply`, and its message ID is stored in the dialog. Only a reply to that message is an answer; any other text is captured to the Inbox (with a hint to reply), so capture never breaks mid-dialog.

Calendar dates are typed as `DD.MM`, `DD.MM HH:MM`, `DD.MM.YYYY` or `DD.MM.YYYY HH:MM` in the user's timezone; without a year the nearest future date is used.
