// What every block of a plugin screen reads (Epic 62 story 62.04): the plugin's words, the
// binding context, and the screen's way to run a button or play a row's clip. PluginScreen
// provides it; a block's test provides its own.
import { createContext, useContext, type ReactNode } from "react";
import { plain } from "../PluginPanel/PluginPanel";
import type { BindContext } from "./bind";
import type { Button, Call, Row } from "./types";

export interface ScreenScope {
  plugin: string;
  /** the plugin's words for a key; a key it has none for shows as itself */
  word: (key: string) => string;
  /** the plugin's words for a key, or `fallback` */
  wordOr: (key: string, fallback: string) => string;
  bind: BindContext;
  busy: boolean;
  admin: boolean;
  /** runs a button (a row's, with that row) */
  run: (button: Button, id: string, row?: Row) => void;
  /** plays a row's clip; `key` names the row while it plays */
  playClip: (call: Call, row: Row, key: string) => void;
  playing: string | null;
}

const noop = () => undefined;

export const EMPTY_SCOPE: ScreenScope = {
  plugin: "",
  word: (k) => k,
  wordOr: (_k, f) => f,
  bind: {},
  busy: false,
  admin: false,
  run: noop,
  playClip: noop,
  playing: null,
};

const ScreenContext = createContext<ScreenScope>(EMPTY_SCOPE);

export function ScreenProvider({ scope, children }: { scope: ScreenScope; children: ReactNode }) {
  return <ScreenContext.Provider value={scope}>{children}</ScreenContext.Provider>;
}

export function useScreen(): ScreenScope {
  return useContext(ScreenContext);
}

/** A value as the text a block shows: plain text, controls removed, at most 200 characters. */
export const shown = (v: unknown, max?: number): string => plain(v, max);

/** A row's key: its id when it has one, else its place. */
export function rowKey(row: Row | null | undefined, index: number): string {
  const id = row?.id;
  return typeof id === "string" || typeof id === "number" ? String(id) : `#${index}`;
}

/** The key caps of a chord, left to right in either direction. */
export function Kbd({ caps }: { caps: string }) {
  return <kbd dir="ltr">{caps}</kbd>;
}
