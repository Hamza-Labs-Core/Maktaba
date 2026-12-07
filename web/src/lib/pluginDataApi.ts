// Epic 62 story 62.05: typed calls for a plugin's declared data inventory
// (api/internal/plugins/inventory, admin only). The inventory shows estimates only ("about");
// exact counts come from a preview the queue counts, whose confirm token the requester reads
// once. Deleting is a separate, confirmed step that runs in batches on the queue.
import { api } from "./api";

export type PluginDataState = "enabled" | "off" | "absent";

export interface DataTable {
  table: string;
  rows_about: number | null;
  bytes_about?: number | null;
}

export interface DataExample {
  title: string;
  detail: string;
  at: string | null;
}

export interface DataGroup {
  group: string;
  label: string;
}

export interface DataCategory {
  id: string;
  label: string;
  what: string;
  on_delete: string;
  rows_about: number | null;
  bytes_about: number | null;
  tables: DataTable[];
  examples: DataExample[] | null;
  examples_complete: boolean;
  groups: DataGroup[] | null;
  batch?: number;
  has_groups?: boolean;
}

export interface BuiltinCategory {
  id: string; // "action_records"
  rows: number;
  oldest: string | null;
  newest: string | null;
}

export interface PluginData {
  plugin: string;
  state: PluginDataState;
  label?: string;
  categories: DataCategory[] | null;
  builtin: BuiltinCategory[] | null;
}

export interface DeletionItem {
  category: string;
  group?: string | null;
}

export type DeletionState =
  | "counting"
  | "previewed"
  | "queued"
  | "running"
  | "done"
  | "failed"
  | "cancelled"
  | "expired";

/** Rows per table, per item key ("<category>" or "<category>:<group>"). */
export type Counts = Record<string, Record<string, number>>;

export interface Deletion {
  id: string;
  plugin: string;
  state: DeletionState;
  items: DeletionItem[];
  counted: Counts | null;
  deleted: Counts | null;
  cursor: Record<string, unknown> | null;
  requested_by: string;
  requested_at: string;
  previewed_at: string | null;
  confirmed_at: string | null;
  finished_at: string | null;
  error: string | null;
  waiting: boolean;
  /** Only for the requester of a previewed deletion, and only once. */
  token?: string;
}

/** The key of an item in counted and deleted. */
export function itemKey(it: DeletionItem): string {
  return it.group ? `${it.category}:${it.group}` : it.category;
}

/** The sum of every table of every item. */
export function total(c: Counts | null | undefined): number {
  if (!c) return 0;
  let s = 0;
  for (const tables of Object.values(c)) for (const v of Object.values(tables)) s += v;
  return s;
}

export const LIVE: readonly DeletionState[] = ["counting", "queued", "running"];

const enc = encodeURIComponent;

export const pluginDataApi = {
  inventory: (id: string, lang: string) =>
    api.get<PluginData>(`/api/plugins/${enc(id)}/data?lang=${enc(lang)}`),
  preview: (id: string, items: DeletionItem[]) =>
    api.post<{ deletion_id: string }>(`/api/plugins/${enc(id)}/data/deletions`, { items }),
  list: (id: string) =>
    api.get<{ deletions: Deletion[] }>(`/api/plugins/${enc(id)}/data/deletions`),
  get: (id: string, did: string) =>
    api.get<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}`),
  confirm: (id: string, did: string, token: string) =>
    api.post<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}/confirm`, { token }),
  cancel: (id: string, did: string) =>
    api.post<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}/cancel`),
};
