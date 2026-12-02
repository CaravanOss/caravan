// Single-key shortcuts, like Linear's. They are ignored while typing in a
// field or while a dialog is open.
import { useEffect, useRef } from "react";

export function isTyping(e: KeyboardEvent): boolean {
  const t = e.target as HTMLElement | null;
  if (!t) return false;
  return t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName);
}

export function dialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null;
}

/**
 * Calls the handler of the pressed key. Keys are matched on KeyboardEvent.key
 * ("s", "?", "Escape", "ArrowDown"…); keys pressed with Ctrl, ⌘ or Alt are ignored.
 * A handler that returns false leaves the key to the browser.
 */
export function useHotkeys(map: Record<string, (e: KeyboardEvent) => void | false>, enabled = true) {
  const ref = useRef(map);
  ref.current = map;
  useEffect(() => {
    if (!enabled) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || isTyping(e) || dialogOpen()) return;
      const handler = ref.current[e.key];
      if (handler && handler(e) !== false) e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [enabled]);
}
