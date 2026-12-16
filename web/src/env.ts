import { createContext, useContext } from "react";
import type { Locale, Strings } from "./i18n";

// Env is what every part of the board needs: the user's language and timezone.
export interface Env {
  locale: Locale;
  tz: string;
  t: Strings;
}

export const EnvContext = createContext<Env | null>(null);

export function useEnv(): Env {
  const env = useContext(EnvContext);
  if (!env) throw new Error("useEnv outside EnvContext");
  return env;
}
