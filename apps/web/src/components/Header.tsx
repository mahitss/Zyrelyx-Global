"use client";

import { GatewayHealth } from "@/app/components/gateway-health";
import type { Actor } from "@/src/lib/types";
import type { StreamState } from "@/src/hooks/useEventStream";

export function Header({
  actor,
  gatewayUrl,
  stream,
  onLogout,
}: {
  actor: Actor;
  gatewayUrl: string;
  stream: StreamState;
  onLogout: () => void;
}) {
  return (
    <header className="topbar">
      <div>
        <p className="brand">SutureHook</p>
        <p className="brand-sub">
          {actor.sub} · {actor.role}
        </p>
      </div>
      <div className="topbar-actions">
        <GatewayHealth gatewayUrl={gatewayUrl} />
        <p className="stream" data-state={stream}>
          Stream {stream}
        </p>
        <button type="button" className="ghost" onClick={onLogout}>
          Log out
        </button>
      </div>
    </header>
  );
}
