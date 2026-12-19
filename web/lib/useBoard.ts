"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { api, ApiError, type State } from "./api";

const POLL_MS = 3000;

/** Polls GET /state so every volunteer sees claims and need changes within a few seconds. */
export function useBoard() {
  const [state, setState] = useState<State | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [lastSync, setLastSync] = useState<Date | null>(null);
  const inFlight = useRef(false);

  const refresh = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    try {
      setState(await api.state());
      setError(null);
      setLastSync(new Date());
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Could not load data.");
    } finally {
      inFlight.current = false;
    }
  }, []);

  useEffect(() => {
    const tick = () => {
      if (document.visibilityState === "visible") void refresh();
    };
    const first = setTimeout(tick, 0);
    const id = setInterval(tick, POLL_MS);
    return () => {
      clearTimeout(first);
      clearInterval(id);
    };
  }, [refresh]);

  return { state, error, lastSync, refresh };
}

// ---- volunteer name, remembered in localStorage ----

const KEY = "br.volunteer";
const CHANGE = "br.volunteer.change";

function subscribe(onChange: () => void) {
  window.addEventListener("storage", onChange);
  window.addEventListener(CHANGE, onChange);
  return () => {
    window.removeEventListener("storage", onChange);
    window.removeEventListener(CHANGE, onChange);
  };
}

export function useVolunteer(): [string, (v: string) => void] {
  const name = useSyncExternalStore(
    subscribe,
    () => localStorage.getItem(KEY) ?? "",
    () => "",
  );
  const update = useCallback((v: string) => {
    localStorage.setItem(KEY, v);
    window.dispatchEvent(new Event(CHANGE));
  }, []);
  return [name, update];
}
