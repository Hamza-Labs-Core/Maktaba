// The pickers a screen's filters and forms share (story 62.04): the libraries this person
// can see, the transcript languages, a plugin's own options and the rule scope.
import { useEffect, useState } from "react";
import { fetchLibrarySummary } from "../../../lib/browse";
import { useI18n } from "../../../lib/i18n";
import { useScreen } from "../context";
import type { InputField } from "../types";

export interface LibraryOption {
  id: string;
  name: string;
}

let libraries: Promise<LibraryOption[]> | null = null;

/** The libraries this person can see, read once per page load. */
export function useLibraryOptions(enabled = true): LibraryOption[] {
  const [list, setList] = useState<LibraryOption[]>([]);
  useEffect(() => {
    if (!enabled) return;
    let gone = false;
    libraries ??= fetchLibrarySummary()
      .then((l) => l.map(({ id, name }) => ({ id, name })))
      .catch(() => {
        libraries = null;
        return [];
      });
    void libraries.then((l) => !gone && setList(l));
    return () => {
      gone = true;
    };
  }, [enabled]);
  return list;
}

/** Forgets the libraries (tests). */
export function resetLibraryOptions(): void {
  libraries = null;
}

/** The transcript languages a picker offers. */
export const LANGUAGES = ["ar", "en", "ur", "fa", "tr", "fr", "id", "ms", "bn"] as const;

/** A language code's name in the app's language; the code itself when it has none. */
export function languageName(code: string, locale: string): string {
  try {
    return new Intl.DisplayNames([locale], { type: "language" }).of(code) ?? code;
  } catch {
    return code;
  }
}

/** The options of a select-like field: [value, its words], the empty value first. */
export function useOptions(f: InputField, emptyLabel: string): Array<[string, string]> {
  const { word, admin } = useScreen();
  const { t, locale } = useI18n();
  const libs = useLibraryOptions(f.kind === "library-picker");
  switch (f.kind) {
    case "library-picker":
      return [["", emptyLabel], ...libs.map((l): [string, string] => [l.id, l.name])];
    case "language-picker":
      return [
        ["", emptyLabel],
        ...LANGUAGES.map((c): [string, string] => [c, languageName(c, locale)]),
      ];
    case "scope-picker":
      return [
        ["library", t("pluginScreen.scope.library")],
        ...(admin ? [["global", t("pluginScreen.scope.global")] as [string, string]] : []),
      ];
    default:
      return [
        ["", emptyLabel],
        ...(f.options ?? []).map(([v, k]): [string, string] => [v, word(k)]),
      ];
  }
}
