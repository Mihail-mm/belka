import type { ListName } from "./api";

export type Locale = "ru" | "en";

const ru = {
  columns: {
    inbox: ["Входящие", "Всё, что ещё не разобрано"],
    next: ["Следующие действия", "Что можно сделать сейчас"],
    waiting: ["Ожидание", "Что делают другие"],
    calendar: ["Календарь", "Привязано к дате"],
    projects: ["Проекты", "Больше одного шага"],
    someday: ["Когда-нибудь", "Не сейчас"],
    notes: ["Заметки", "Полезно знать"],
  } satisfies Record<ListName | "projects", [string, string]>,
  addPlaceholder: "Записать мысль во «Входящие»…",
  add: "Добавить",
  dropHere: "Перетащите карточку сюда",
  empty: "Пусто",
  more: "Показаны первые 300 — остальные в боте",
  trash: "Корзина",
  done: "Готово",
  noNextAction: "нет следующего действия",
  nextActions: (n: number) => `${n} след. ${n === 1 ? "действие" : n >= 2 && n <= 4 ? "действия" : "действий"}`,
  waitingFor: "ждём",
  since: "с",
  expected: "к",
  readOnly: "из вашего Google-календаря",
  // Card dialog
  close: "Закрыть",
  notes: "Заметки",
  notesPlaceholder: "Подробности, ссылки, мысли…",
  saved: "Сохранено",
  props: {
    title: "Свойства",
    list: "Список",
    context: "Контекст",
    project: "Проект",
    due: "Дата",
    waitingFor: "Ждём",
    waitingSince: "Ждём с",
    expected: "Ответ к",
    source: "Источник",
  },
  moveTo: "Перенести в",
  openInTelegram: "Открыть в Telegram",
  sentToTelegram: "Отправил в чат с ботом",
  videoUnavailable: "Видео больше 20 МБ — его можно посмотреть в Telegram.",
  // Move dialog
  chooseContext: "Где это сделать?",
  whoWaiting: "Кого ждём?",
  expectedOn: "Когда ждать ответ (необязательно)",
  date: "Дата",
  time: "Время (пусто — весь день)",
  outcome: "Какой результат будет означать, что проект готов?",
  plan: "План (необязательно)",
  firstStep: "Первый шаг",
  firstStepContext: "Где сделать первый шаг?",
  cancel: "Отмена",
  save: "Сохранить",
  // Sign-in
  signInTitle: "Белка — доска дел",
  signInText: "Войдите через Telegram, чтобы увидеть свои списки.",
  startBotFirst: "Сначала откройте бота и нажмите «Старт»:",
  signInFailed: "Не удалось войти. Попробуйте ещё раз.",
  signOut: "Выйти",
  // Errors
  errors: {
    not_open: "Эта запись уже сделана или удалена.",
    read_only: "Событие Google-календаря меняется только в Google.",
    context_not_found: "Этот контекст удалили — выберите другой.",
    empty_content: "Пустой текст.",
    unauthorized: "Сессия закончилась — войдите снова.",
    internal: "Что-то пошло не так. Попробуйте ещё раз.",
  } as Record<string, string>,
};

type Strings = typeof ru;

const en: Strings = {
  columns: {
    inbox: ["Inbox", "Everything not sorted yet"],
    next: ["Next actions", "What you can do now"],
    waiting: ["Waiting for", "What others are doing"],
    calendar: ["Calendar", "Bound to a date"],
    projects: ["Projects", "More than one step"],
    someday: ["Someday", "Not now"],
    notes: ["Notes", "Good to know"],
  },
  addPlaceholder: "Capture a thought into the Inbox…",
  add: "Add",
  dropHere: "Drop a card here",
  empty: "Empty",
  more: "The first 300 are shown; the rest are in the bot",
  trash: "Trash",
  done: "Done",
  noNextAction: "no next action",
  nextActions: (n: number) => `${n} next action${n === 1 ? "" : "s"}`,
  waitingFor: "waiting for",
  since: "since",
  expected: "by",
  readOnly: "from your Google calendar",
  close: "Close",
  notes: "Notes",
  notesPlaceholder: "Details, links, thoughts…",
  saved: "Saved",
  props: {
    title: "Properties",
    list: "List",
    context: "Context",
    project: "Project",
    due: "Date",
    waitingFor: "Waiting for",
    waitingSince: "Waiting since",
    expected: "Expected by",
    source: "Source",
  },
  moveTo: "Move to",
  openInTelegram: "Open in Telegram",
  sentToTelegram: "Sent to your chat with the bot",
  videoUnavailable: "The video is over 20 MB: watch it in Telegram.",
  chooseContext: "Where can you do it?",
  whoWaiting: "Who are you waiting for?",
  expectedOn: "When is the answer expected (optional)",
  date: "Date",
  time: "Time (empty: all day)",
  outcome: "What outcome means the project is done?",
  plan: "Plan (optional)",
  firstStep: "First step",
  firstStepContext: "Where can the first step be done?",
  cancel: "Cancel",
  save: "Save",
  signInTitle: "Belka board",
  signInText: "Sign in with Telegram to see your lists.",
  startBotFirst: "Open the bot and press Start first:",
  signInFailed: "Could not sign in. Please try again.",
  signOut: "Sign out",
  errors: {
    not_open: "This item is already done or deleted.",
    read_only: "A Google calendar event can only be changed in Google.",
    context_not_found: "That context was deleted: pick another one.",
    empty_content: "The text is empty.",
    unauthorized: "The session has ended: sign in again.",
    internal: "Something went wrong. Please try again.",
  },
};

export function strings(locale: Locale): Strings {
  return locale === "ru" ? ru : en;
}

// browserLocale is the language before the user's own setting is known.
export function browserLocale(): Locale {
  return navigator.language.toLowerCase().startsWith("ru") ? "ru" : "en";
}

export type { Strings };
