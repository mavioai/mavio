// The languages releases are parsed into. The server names them by their
// English names, as libs/release does; the UI shows them in its own language.
import { locale, t } from "./i18n.ts";

/** The BCP 47 tag of each language, by its English name. */
const codes: Record<string, string> = {
  English: "en", French: "fr", Spanish: "es", German: "de", Italian: "it", Danish: "da", Dutch: "nl", Japanese: "ja",
  Icelandic: "is", Chinese: "zh", Russian: "ru", Polish: "pl", Vietnamese: "vi", Swedish: "sv", Norwegian: "no",
  Finnish: "fi", Turkish: "tr", Portuguese: "pt", Flemish: "nl-BE", Greek: "el", Korean: "ko", Hungarian: "hu",
  Hebrew: "he", Lithuanian: "lt", Czech: "cs", Arabic: "ar", Hindi: "hi", Bulgarian: "bg", Malayalam: "ml",
  Ukrainian: "uk", Slovak: "sk", Thai: "th", "Portuguese (Brazil)": "pt-BR", "Spanish (Latino)": "es-419",
  Romanian: "ro", Latvian: "lv", Persian: "fa", Catalan: "ca", Croatian: "hr", Serbian: "sr", Bosnian: "bs",
  Estonian: "et", Tamil: "ta", Indonesian: "id", Macedonian: "mk", Slovenian: "sl", Bengali: "bn", Telugu: "te",
  Kannada: "kn", Albanian: "sq", Afrikaans: "af", Marathi: "mr", Tagalog: "tl", Urdu: "ur", Romansh: "rm",
  Mongolian: "mn", Georgian: "ka",
};

/** The languages releases are parsed into, by their English names. */
export const releaseLanguages = Object.keys(codes);

const names = new Intl.DisplayNames([locale], { type: "language", fallback: "none" });

/** The name in the UI's language of a release language the server names in English. */
export function releaseLanguageName(name: string): string {
  switch (name) {
    case "Unknown":
      return t("acquisition.languageUnknown");
    case "Original":
      return t("acquisition.languageOriginal");
    case "Any":
      return t("acquisition.languageAny");
  }
  const code = codes[name];
  return (code && names.of(code)) || name;
}

/** The names in the UI's language of release languages, joined. */
export const releaseLanguageList = (names: readonly string[]) => names.map(releaseLanguageName).join(", ");
