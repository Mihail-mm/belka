// The parts of Telegram's Mini App bridge (telegram-web-app.js) the board uses.
interface TelegramWebApp {
  initData: string;
  ready(): void;
  expand(): void;
}

interface Window {
  Telegram?: { WebApp?: TelegramWebApp };
  // The Login Widget calls it with the signed user fields.
  onTelegramAuth?: (user: Record<string, unknown>) => void;
}
