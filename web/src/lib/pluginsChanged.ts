// "A plugin on this home changed" (Epic 11 story 11.15): said by the calls that switch,
// install, update or remove one (lib/pluginsApi), heard by what keeps a list of plugins'
// parts (PluginScreen/screens), so the menu follows at once in the app that made the change.
// Another open app hears `capabilities_changed` instead (lib/capabilities).
const listeners = new Set<() => void>();

export function onPluginsChanged(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

/** Passes `call` through and says so once it has ended: a failed one may have changed things. */
export function changesPlugins<T>(call: Promise<T>): Promise<T> {
  const said = () => listeners.forEach((l) => l());
  call.then(said, said);
  return call;
}
