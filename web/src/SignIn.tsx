import { useEffect, useRef, useState } from "react";
import { ApiError, api, session } from "./api";
import { useEnv } from "./env";

// SignIn shows the Telegram Login Widget. It works only on the domain set for the bot
// with /setdomain in @BotFather.
export function SignIn({ problem, onSignedIn }: { problem?: string; onSignedIn: () => void }) {
  const { t } = useEnv();
  const widget = useRef<HTMLDivElement>(null);
  const [botUsername, setBotUsername] = useState("");
  const [error, setError] = useState(problem);

  useEffect(() => {
    api.config().then((c) => setBotUsername(c.bot_username), () => setError("internal"));
  }, []);

  useEffect(() => {
    if (!botUsername || !widget.current) return;
    window.onTelegramAuth = (user) => {
      api.signInWidget(user).then(
        ({ token }) => {
          session.save(token);
          onSignedIn();
        },
        (err) => setError(err instanceof ApiError ? err.code : "internal"),
      );
    };
    const script = document.createElement("script");
    script.src = "https://telegram.org/js/telegram-widget.js?22";
    script.async = true;
    script.dataset.telegramLogin = botUsername;
    script.dataset.size = "large";
    script.dataset.onauth = "onTelegramAuth(user)";
    script.dataset.requestAccess = "write";
    widget.current.replaceChildren(script);
  }, [botUsername, onSignedIn]);

  const botLink = `https://t.me/${botUsername}`;
  return (
    <main className="sign-in">
      <h1>{t.signInTitle}</h1>
      <p>{t.signInText}</p>
      <div ref={widget} />
      {error === "start_bot_first" && (
        <p className="problem">
          {t.startBotFirst} <a href={botLink}>@{botUsername}</a>
        </p>
      )}
      {error && error !== "start_bot_first" && <p className="problem">{t.errors[error] ?? t.signInFailed}</p>}
    </main>
  );
}
