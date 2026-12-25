// A library's page kept up to date by itself: the server's /ws/library/{id}
// feed says when the library's videos changed (`library.changed`), and the
// page reads itself again, quietly.
//
// What the viewer looks at must not jump under them: the read waits while the
// page is scrolled down or busy (cards being selected), and is made once it is
// back at the top and free. Only a visible tab holds the feed (a browser
// allows few open connections to a home); coming back to the tab, or the feed
// coming back, counts as a change, since one may have been missed.
import { useCallback, useEffect, useRef } from "react";
import { subscribe } from "./ws";

export const LIBRARY_CHANGED = "library.changed";

/** The least time between two of a page's reads: a scan adds videos for a while. */
export const REFRESH_EVERY_MS = 10_000;

/** Scrolled no further than this is the top of the page. */
const TOP_PX = 80;

export const atPageTop = () =>
  Math.max(document.getElementById("mkt-main")?.scrollTop ?? 0, window.scrollY) <= TOP_PX;

/**
 * Calls `refresh` when library `id` changed (undefined: never), once the page
 * is at its top and not `busy`. The returned `stale` puts a change back: a
 * read that could not be used is made again later.
 */
export function useLibraryChanges(
  id: string | undefined,
  refresh: () => void,
  busy = false
): { stale: () => void } {
  const now = useRef({ refresh, busy });
  now.current = { refresh, busy };
  // set while the feed is followed: look whether a waiting read can be made
  const look = useRef<(() => void) | null>(null);
  const changed = useRef(false);

  useEffect(() => {
    changed.current = false;
    if (!id) return;
    let last = -Infinity;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let leave: (() => void) | null = null;

    const run = () => {
      if (!changed.current || timer || document.hidden || now.current.busy || !atPageTop()) return;
      const wait = last + REFRESH_EVERY_MS - Date.now();
      if (wait > 0) {
        timer = setTimeout(
          () => {
            timer = null;
            run();
          },
          Math.min(wait, REFRESH_EVERY_MS)
        ); // a clock set back must not hold it
        return;
      }
      changed.current = false;
      // set first: a refresh that calls stale() at once waits its turn, it does
      // not run again here
      last = Date.now();
      now.current.refresh();
    };
    const mark = () => {
      changed.current = true;
      run();
    };
    const follow = () => {
      leave ??= subscribe(
        `library/${id}`,
        (ev) => {
          if (ev.type === LIBRARY_CHANGED) mark();
        },
        mark
      );
    };
    const onVisibility = () => {
      if (document.hidden) {
        leave?.();
        leave = null;
      } else {
        follow();
        mark();
      }
    };

    look.current = run;
    if (!document.hidden) follow();
    document.addEventListener("visibilitychange", onVisibility);
    // the shell's main scrolls, or the window on a phone (a scroll event does
    // not bubble, but it is captured)
    document.addEventListener("scroll", run, { capture: true, passive: true });
    return () => {
      look.current = null;
      if (timer) clearTimeout(timer);
      leave?.();
      document.removeEventListener("visibilitychange", onVisibility);
      document.removeEventListener("scroll", run, { capture: true });
    };
  }, [id]);

  useEffect(() => {
    if (!busy) look.current?.();
  }, [busy]);

  const stale = useCallback(() => {
    changed.current = true;
    look.current?.();
  }, []);
  return { stale };
}
