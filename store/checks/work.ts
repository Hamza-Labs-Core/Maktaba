// What a plugin's work starts from, where its result goes, and so which of the two kinds it
// is: a person waits on it ("interactive"), or it works through a queue ("background"). Epic
// 54, story 54.54. Nobody writes the kind: it follows from the signed manifest, by the rule
// the home uses (shared/components: PluginWork and ResponseOf), held to it by the cases of
// shared/plugins/testdata/work.json.
import DATA from "./components.json";

export interface Work {
  starts: string[];
  gives: string[];
  response: "interactive" | "background";
}

export function responseOf(starts: string[], gives: string[]): Work["response"] {
  return starts.includes("person") || gives.includes("air") ? "interactive" : "background";
}

/**
 * The work of a manifest (normalised, as the validator answers it). One of Maktaba's own
 * plugins names its component, and the component's catalog entry says it; any other plugin
 * runs queued jobs, and gives files when its permissions let it write them. Undefined: one
 * of Maktaba's own whose component this store does not know yet, so nothing is claimed.
 */
export function workOf(manifest: Record<string, unknown>): Work | undefined {
  const component = (manifest.trusted as { component?: string } | null | undefined)?.component;
  if (component) {
    const all = DATA.components as Record<string, { starts: string[]; gives: string[] }>;
    const c = Object.hasOwn(all, component) ? all[component] : undefined;
    return c && { ...c, response: responseOf(c.starts, c.gives) };
  }
  const caps = manifest.capabilities as { required?: string[]; optional?: string[] } | undefined;
  const files = [...(caps?.required ?? []), ...(caps?.optional ?? [])].some((c) => c === "subtitles.write" || c === "artwork.write");
  const starts = ["work"];
  const gives = files ? ["metadata", "files"] : ["metadata"];
  return { starts, gives, response: responseOf(starts, gives) };
}

/**
 * The kind of a stored manifest, for the catalog: undefined for one this code cannot read,
 * so one bad row leaves its own listing without a tag and never stops the catalog.
 */
export function kindOfStored(manifest: string): Work["response"] | undefined {
  try {
    const m = JSON.parse(manifest) as { capabilities?: Record<string, unknown>; trusted?: { component?: unknown } | null };
    // the validator writes both lists and a component that is text: anything else is no
    // manifest of its making, and gets no guess
    const list = (v: unknown) => Array.isArray(v) && v.every((c) => typeof c === "string");
    if (!list(m.capabilities?.required) || !list(m.capabilities?.optional)) return undefined;
    if (m.trusted && typeof m.trusted.component !== "string") return undefined;
    return workOf(m)?.response;
  } catch {
    return undefined;
  }
}
