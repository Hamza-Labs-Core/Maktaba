import { Fragment, useEffect, useId, useRef, useState } from "react";
import type { KeyboardEvent, MouseEvent, ReactNode } from "react";
import { clsx } from "../internal/clsx";
import "./menu.css";

// Story 17.2 — Menu. A button trigger that opens an ARIA menu:
// role="menu"/"menuitem", Up/Down/Home/End roving focus, a letter moves to
// the next item that starts with it, Escape closes and returns focus to the
// trigger, outside-click closes. Items invoke `onSelect` then close.
//
// Story 11.15 — an item may be a link (`href`: it opens in a new tab with the
// usual keys), carry an icon and a trailing note, start a new section, or
// keep the menu open (a setting that changes in place).

export interface MenuItem {
  id: string;
  label: ReactNode;
  onSelect: () => void;
  disabled?: boolean;
  /** makes the item a link; a plain click still calls `onSelect`, not the browser */
  href?: string;
  icon?: ReactNode;
  /** a trailing note: a setting's value, a count */
  meta?: ReactNode;
  /** a line above the item */
  separatorBefore?: boolean;
  /** the page on screen */
  current?: boolean;
  keepOpen?: boolean;
}

export interface MenuProps {
  trigger: ReactNode;
  items: MenuItem[];
  className?: string;
  /** the button's name when `trigger` is not words */
  triggerLabel?: string;
  triggerClassName?: string;
  /** the side of the trigger the list lines up with */
  align?: "start" | "end";
  /** shown above the items (who is signed in) */
  header?: ReactNode;
}

const plainClick = (e: MouseEvent) =>
  e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;

export function Menu({
  trigger,
  items,
  className,
  triggerLabel,
  triggerClassName,
  align = "start",
  header,
}: MenuProps) {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const id = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const itemRefs = useRef<Array<HTMLElement | null>>([]);

  const enabledIndexes = items.map((it, i) => (it.disabled ? -1 : i)).filter((i) => i >= 0);

  useEffect(() => {
    if (!open) return;
    function onDown(e: Event) {
      if (
        !listRef.current?.contains(e.target as Node) &&
        !triggerRef.current?.contains(e.target as Node)
      ) {
        setOpen(false);
      }
    }
    // the window's capture phase: the desktop app's drag region stops a press on the
    // document before a listener there hears it
    window.addEventListener("pointerdown", onDown, true);
    window.addEventListener("mousedown", onDown, true);
    return () => {
      window.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("mousedown", onDown, true);
    };
  }, [open]);

  useEffect(() => {
    if (open) itemRefs.current[activeIndex]?.focus();
  }, [open, activeIndex]);

  function openMenu(at: "first" | "last" = "first") {
    setActiveIndex((at === "last" ? enabledIndexes.at(-1) : enabledIndexes[0]) ?? 0);
    setOpen(true);
  }

  function close(restoreFocus = true) {
    setOpen(false);
    if (restoreFocus) triggerRef.current?.focus();
  }

  function move(dir: 1 | -1) {
    if (enabledIndexes.length === 0) return;
    const pos = enabledIndexes.indexOf(activeIndex);
    const nextPos = (pos + dir + enabledIndexes.length) % enabledIndexes.length;
    setActiveIndex(enabledIndexes[nextPos]!);
  }

  /** The next item, after the focused one, whose words start with `letter`. */
  function jump(letter: string) {
    const from = enabledIndexes.indexOf(activeIndex) + 1;
    const order = [...enabledIndexes.slice(from), ...enabledIndexes.slice(0, from)];
    const hit = order.find((i) =>
      itemRefs.current[i]?.textContent?.trim().toLowerCase().startsWith(letter.toLowerCase())
    );
    if (hit !== undefined) setActiveIndex(hit);
  }

  function onListKeyDown(e: KeyboardEvent<HTMLDivElement>) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      move(1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      move(-1);
    } else if (e.key === "Home") {
      e.preventDefault();
      setActiveIndex(enabledIndexes[0] ?? 0);
    } else if (e.key === "End") {
      e.preventDefault();
      setActiveIndex(enabledIndexes[enabledIndexes.length - 1] ?? 0);
    } else if (e.key === "Escape") {
      e.preventDefault();
      close();
    } else if (e.key === "Tab") {
      close(false);
    } else if (e.key === " " && items[activeIndex]?.href) {
      // Space presses a button by itself, but not a link
      e.preventDefault();
      itemRefs.current[activeIndex]?.click();
    } else if (e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey && !e.altKey) {
      // the app's own one-letter shortcuts stay out of an open menu
      e.preventDefault();
      e.stopPropagation();
      jump(e.key);
    }
  }

  function choose(item: MenuItem) {
    item.onSelect();
    if (!item.keepOpen) close();
  }

  return (
    <div className={clsx("mk-menu", className)}>
      <button
        ref={triggerRef}
        type="button"
        className={clsx("mk-menu__trigger", triggerClassName)}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-label={triggerLabel}
        title={triggerLabel}
        onClick={() => (open ? close() : openMenu())}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            openMenu();
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            openMenu("last");
          }
        }}
      >
        {trigger}
      </button>
      {open && (
        <div
          ref={listRef}
          className={clsx("mk-menu__list", align === "end" && "mk-menu__list--end")}
          onKeyDown={onListKeyDown}
        >
          {header && <div className="mk-menu__header">{header}</div>}
          <div id={id} role="menu" aria-label={triggerLabel} className="mk-menu__items">
            {items.map((item, i) => {
              const shared = {
                role: "menuitem",
                className: "mk-menu__item",
                tabIndex: i === activeIndex ? 0 : -1,
                "aria-current": item.current ? ("page" as const) : undefined,
              };
              const words = (
                <>
                  {item.icon}
                  <span className="mk-menu__label">{item.label}</span>
                  {item.meta !== undefined && item.meta !== null && (
                    <>
                      {" "}
                      <span className="mk-menu__meta">{item.meta}</span>
                    </>
                  )}
                </>
              );
              return (
                <Fragment key={item.id}>
                  {item.separatorBefore && <div role="separator" className="mk-menu__separator" />}
                  {item.href && !item.disabled ? (
                    <a
                      {...shared}
                      ref={(el) => {
                        itemRefs.current[i] = el;
                      }}
                      href={item.href}
                      onClick={(e) => {
                        if (!plainClick(e)) return;
                        e.preventDefault();
                        choose(item);
                      }}
                    >
                      {words}
                    </a>
                  ) : (
                    <button
                      {...shared}
                      ref={(el) => {
                        itemRefs.current[i] = el;
                      }}
                      type="button"
                      disabled={item.disabled}
                      onClick={() => choose(item)}
                    >
                      {words}
                    </button>
                  )}
                </Fragment>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
