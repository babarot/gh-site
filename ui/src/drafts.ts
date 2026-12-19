import { useCallback, useEffect, useState } from "react";

// Drafts are what is being written, kept in the browser as it is typed so
// a page closed or reloaded does not lose it. Sent, it is dropped.
const prefix = "gh-site:draft:";

export function readDraft(key: string): string | null {
  try {
    return localStorage.getItem(prefix + key);
  } catch {
    return null;
  }
}

export function dropDraft(key: string) {
  try {
    localStorage.removeItem(prefix + key);
  } catch {
    // storage refused: nothing kept
  }
}

// addToDraft puts text at the end of the draft under key, and tells the
// page that shows it.
export function addToDraft(key: string, text: string) {
  const now = readDraft(key) ?? "";
  const next = now.trim() ? now.replace(/\n*$/, "\n\n") + text : text;
  try {
    localStorage.setItem(prefix + key, next);
  } catch {
    // storage refused: the text still goes to the page
  }
  window.dispatchEvent(new CustomEvent<Added>("gh-site:draft", { detail: { key, value: next } }));
}

type Added = { key: string; value: string };

// useDraft is a text kept as a draft under key; initial is used when none
// is kept.
export function useDraft(key: string, initial = ""): [string, (v: string) => void, () => void] {
  const [value, setValue] = useState(() => readDraft(key) ?? initial);
  useEffect(() => {
    const added = (e: Event) => {
      const d = (e as CustomEvent<Added>).detail;
      if (d.key === key) setValue(d.value);
    };
    window.addEventListener("gh-site:draft", added);
    return () => window.removeEventListener("gh-site:draft", added);
  }, [key]);
  const set = useCallback(
    (v: string) => {
      setValue(v);
      try {
        if (v === initial || v === "") localStorage.removeItem(prefix + key);
        else localStorage.setItem(prefix + key, v);
      } catch {
        // storage full or refused: the text stays on the page
      }
    },
    [key, initial],
  );
  const drop = useCallback(() => {
    dropDraft(key);
    setValue(initial);
  }, [key, initial]);
  return [value, set, drop];
}
