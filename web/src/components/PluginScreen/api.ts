// The plugin screens API as the web app calls it (Epic 62 stories 62.02 and 62.04):
//
//   GET  /api/plugin-screens?lang=                   {screens: ScreenEntry[]}
//   GET  /api/plugins/{id}/screens/{screen}?lang=    ScreenAnswer
//   POST /api/plugins/{id}/actions/{name}            {result, undo_args?} | 409 plugin_off …
//   POST /api/plugins/{id}/uploads                   multipart `file` (text/csv) → {upload_id}
//   GET  /api/plugins/{id}/downloads/{token}         the file, once
//
// A refusal is a problem with a `code`; its words are plugins.error.<code> in English and
// Arabic (shared/api/problems.json lists each).
import { api, ApiError, downloadBlob } from "../../lib/api";
import { errorText } from "../../lib/errorText";
import type { ScreenAnswer, ScreenEntry } from "./types";

const enc = encodeURIComponent;

export interface ActionAnswer {
  result: unknown;
  undo_args?: unknown;
}

export const screensApi = {
  list: async (lang?: string): Promise<ScreenEntry[]> => {
    const r = await api.get<{ screens?: ScreenEntry[] | null }>(
      `/api/plugin-screens${lang ? `?lang=${enc(lang)}` : ""}`
    );
    return Array.isArray(r?.screens) ? r.screens : [];
  },
  screen: (plugin: string, id: string, lang: string) =>
    api.get<ScreenAnswer>(`/api/plugins/${enc(plugin)}/screens/${enc(id)}?lang=${enc(lang)}`),
  action: (plugin: string, name: string, args: Record<string, unknown>) =>
    api.post<ActionAnswer>(`/api/plugins/${enc(plugin)}/actions/${enc(name)}`, args),
  upload: async (plugin: string, file: File): Promise<string> => {
    const form = new FormData();
    // the home takes text/csv only; a .csv a system names otherwise is still sent as one
    const csv =
      file.type === "text/csv" || !/\.csv$/i.test(file.name)
        ? file
        : new File([file], file.name, { type: "text/csv" });
    form.append("file", csv);
    const r = await api.post<{ upload_id: string }>(`/api/plugins/${enc(plugin)}/uploads`, form);
    return r.upload_id;
  },
};

/** Only the home's own download route of this plugin; never another URL an answer names. */
export function downloadPath(plugin: string, url: unknown): string | null {
  if (typeof url !== "string") return null;
  const m = /^\/api\/plugins\/([^/?#]+)\/downloads\/([0-9a-f]{32,64})$/.exec(url);
  return m && decodeURIComponent(m[1]!) === plugin ? url : null;
}

/** Follows a download an action answered (`then: download`). */
export async function followDownload(plugin: string, result: unknown): Promise<boolean> {
  const url =
    result && typeof result === "object" ? (result as Record<string, unknown>).url : undefined;
  const path = downloadPath(plugin, url);
  if (!path) return false;
  await downloadBlob(path, "download");
  return true;
}

/** The problem codes of the screens API (each has plugins.error.<code>). */
export const SCREEN_CODES = [
  "plugin_off",
  "plugin_action_forbidden",
  "plugin_action_library",
  "plugin_action_invalid",
  "plugin_action_unknown",
  "plugin_upload_invalid",
  "plugin_action_needs_postgres",
] as const;

/** A refusal's screens-API code, or null. */
export function screenProblemCode(e: unknown): (typeof SCREEN_CODES)[number] | null {
  if (!(e instanceof ApiError)) return null;
  const code = e.problem.code;
  return (SCREEN_CODES as readonly string[]).includes(code ?? "")
    ? (code as (typeof SCREEN_CODES)[number])
    : null;
}

/** Whether a call failed because the plugin is off (409 plugin_off). */
export function isPluginOff(e: unknown): boolean {
  return e instanceof ApiError && e.status === 409 && e.problem.code === "plugin_off";
}

type T = (key: string, vars?: Record<string, string | number>) => string;

/** The sentence a screen shows for a failed call, in the app's words. */
export function screenErrorText(e: unknown, t: T, admin: boolean): string {
  const code = screenProblemCode(e);
  return code ? t(`plugins.error.${code}`) : errorText(e, t, { admin });
}
