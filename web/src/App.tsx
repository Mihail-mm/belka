import { useEffect, useState } from "react";
import { ApiError, api, session, type Me } from "./api";
import { BoardView } from "./Board";
import { EnvContext } from "./env";
import { browserLocale, strings } from "./i18n";
import { SignIn } from "./SignIn";

type State = { phase: "loading" } | { phase: "signIn"; problem?: string } | { phase: "ready"; me: Me };

// signInFromTelegram: inside Telegram the Mini App is already signed by Telegram,
// so the user never sees a login screen there.
async function signInFromTelegram(): Promise<void> {
  const tg = window.Telegram?.WebApp;
  if (!tg?.initData) return;
  tg.ready();
  tg.expand();
  const { token } = await api.signInWebApp(tg.initData);
  session.save(token);
}

export function App() {
  const [state, setState] = useState<State>({ phase: "loading" });

  const load = async () => {
    try {
      await signInFromTelegram();
      if (!session.token()) {
        setState({ phase: "signIn" });
        return;
      }
      setState({ phase: "ready", me: await api.me() });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) session.clear();
      setState({ phase: "signIn", problem: err instanceof ApiError ? err.code : "internal" });
    }
  };

  useEffect(() => {
    void load();
  }, []);

  if (state.phase === "loading") return <div className="splash">🐿</div>;
  if (state.phase === "signIn") {
    const locale = browserLocale();
    return (
      <EnvContext.Provider value={{ locale, tz: Intl.DateTimeFormat().resolvedOptions().timeZone, t: strings(locale) }}>
        <SignIn problem={state.problem} onSignedIn={load} />
      </EnvContext.Provider>
    );
  }
  const { me } = state;
  return (
    <EnvContext.Provider value={{ locale: me.locale, tz: me.timezone, t: strings(me.locale) }}>
      <BoardView
        googleCalendar={me.google_calendar}
        onSignedOut={() => {
          session.clear();
          setState({ phase: "signIn" });
        }}
      />
    </EnvContext.Provider>
  );
}
