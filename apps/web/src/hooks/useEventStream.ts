"use client";

import { useEffect, useRef, useState } from "react";

import { eventSocketUrl, issueTicket } from "@/src/lib/api";
import type { LiveEvent } from "@/src/lib/types";

export type StreamState = "idle" | "connecting" | "live" | "reconnecting" | "error";

export function useEventStream(enabled: boolean, onEvent: (event: LiveEvent) => void): StreamState {
  const [state, setState] = useState<StreamState>("connecting");
  const handler = useRef(onEvent);

  useEffect(() => {
    handler.current = onEvent;
  }, [onEvent]);

  useEffect(() => {
    if (!enabled) {
      return;
    }

    let closed = false;
    let socket: WebSocket | null = null;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;

    const schedule = () => {
      if (closed) return;
      const delay = Math.min(15000, 1000 * 2 ** Math.min(attempt, 4));
      attempt += 1;
      setState("reconnecting");
      timer = setTimeout(() => {
        void connect();
      }, delay);
    };

    const connect = async () => {
      if (closed) return;
      setState(attempt === 0 ? "connecting" : "reconnecting");
      try {
        const issued = await issueTicket();
        if (closed) return;
        socket = new WebSocket(eventSocketUrl(issued.ticket));
        socket.onopen = () => {
          attempt = 0;
          setState("live");
        };
        socket.onmessage = (message) => {
          try {
            const parsed = JSON.parse(String(message.data)) as LiveEvent;
            if (parsed && typeof parsed.type === "string") {
              handler.current(parsed);
            }
          } catch {
            // Ignore a frame that is not a live event.
          }
        };
        socket.onerror = () => {
          socket?.close();
        };
        socket.onclose = () => {
          socket = null;
          if (!closed) schedule();
        };
      } catch {
        if (!closed) {
          setState("error");
          schedule();
        }
      }
    };

    const start = setTimeout(() => {
      void connect();
    }, 0);

    return () => {
      closed = true;
      clearTimeout(start);
      if (timer) clearTimeout(timer);
      socket?.close();
    };
  }, [enabled]);

  return enabled ? state : "idle";
}
