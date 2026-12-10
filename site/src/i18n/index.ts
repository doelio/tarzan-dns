import en from "./en.json";
import fr from "./fr.json";
import es from "./es.json";
import nl from "./nl.json";
import de from "./de.json";

export const langs = ["en", "fr", "es", "nl", "de"] as const;
export type Lang = (typeof langs)[number];
const tables: Record<Lang, Record<string, string>> = { en, fr, es, nl, de };

// Returns the lookup function for one language; missing keys fall back to English.
export function strings(lang: Lang) {
  return (key: string, vars: Record<string, string | number> = {}) => {
    let s = tables[lang][key] ?? (en as Record<string, string>)[key] ?? key;
    for (const k in vars) s = s.replace(`{${k}}`, String(vars[k]));
    return s;
  };
}
export const href = (lang: Lang) => (lang === "en" ? "/" : `/${lang}/`);
