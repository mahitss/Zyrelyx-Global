"use client";

import { useState } from "react";

import type { Approval, EventRecord, HealingRun, RouteRecord } from "@/src/lib/types";

const STEPS: Array<{ id: string; label: string; hint: string }> = [
  {
    id: "create",
    label: "Create Route",
    hint: "Add a route in the Routes panel.",
  },
  {
    id: "valid",
    label: "Valid Order",
    hint: "Send a valid webhook via the simulator.",
  },
  {
    id: "drift",
    label: "Inject Drift",
    hint: "Send a drifted order to quarantine it.",
  },
  {
    id: "heal",
    label: "Heal & Approve",
    hint: "Heal the DLQ event and approve the transform.",
  },
  {
    id: "replay",
    label: "Canary Replay",
    hint: "Replay the canary to promote the transform.",
  },
];

type StagedItem = { run: HealingRun };

export function DemoStepper({
  routes,
  events,
  pending,
  staged,
  collapsed,
}: {
  routes: RouteRecord[];
  events: EventRecord[];
  pending: Approval[];
  staged: StagedItem[];
  collapsed?: boolean;
}) {
  const [isCollapsed, setIsCollapsed] = useState(collapsed ?? false);

  const hasRoute = routes.length > 0;
  const hasDelivered = events.some((e) => e.status === "delivered");
  const hasDlq = events.some((e) => e.status === "dlq");
  const hasApprovedOrStaged =
    pending.some((p) => p.decision === "approved") || staged.length > 0;
  const hasActiveTransform = routes.some((r) => r.active_transform_version);

  const completed = new Set<string>();
  if (hasRoute) completed.add("create");
  if (hasDelivered) completed.add("valid");
  if (hasDlq) completed.add("drift");
  if (hasApprovedOrStaged) completed.add("heal");
  if (hasActiveTransform) completed.add("replay");

  const currentIndex = STEPS.findIndex((s) => !completed.has(s.id));
  const currentStep =
    currentIndex === -1 ? STEPS[STEPS.length - 1] : STEPS[currentIndex];

  const allDone = completed.size === STEPS.length;

  return (
    <section className="panel" aria-labelledby="demo-stepper-title">
      <div className="panel-head">
        <button
          type="button"
          onClick={() => setIsCollapsed((c) => !c)}
          className="ghost stepper-toggle"
        >
          {isCollapsed ? "Show demo guide" : "Hide demo guide"}
        </button>
        <div>
          <h2 id="demo-stepper-title">Guided demo</h2>
          <p>Complete the self-healing loop in 60 seconds.</p>
        </div>
      </div>
      {isCollapsed ? null : (
        <>
          <div className="demo-stepper">
            {STEPS.map((step, i) => {
              const done = completed.has(step.id);
              const isCurrent = i === currentIndex;
              return (
                <div
                  key={step.id}
                  className={`demo-step ${done ? "done" : ""} ${isCurrent ? "current" : ""}`}
                >
                  <span className="step-number">{i + 1}</span>
                  <span className="step-label">{step.label}</span>
                  {done ? <span className="step-done">done</span> : null}
                </div>
              );
            })}
          </div>
          <p className="demo-hint">
            {allDone
              ? "Full loop complete — check the topology and audit log."
              : currentStep.hint}
          </p>
        </>
      )}
    </section>
  );
}
