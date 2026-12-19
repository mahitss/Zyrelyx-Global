"use client";

import dynamic from "next/dynamic";

import type { LiveEvent } from "@/src/lib/types";

const TopologyCanvas = dynamic(() => import("./TopologyCanvas").then((mod) => mod.TopologyCanvas), {
  ssr: false,
  loading: () => <p className="muted topology-loading">Loading topology</p>,
});

export function TopologyMount({ event }: { event: LiveEvent | null }) {
  return <TopologyCanvas event={event} />;
}
