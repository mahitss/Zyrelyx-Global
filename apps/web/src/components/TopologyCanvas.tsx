"use client";

import { useEffect, useRef, useState } from "react";
import * as THREE from "three";

import type { LiveEvent } from "@/src/lib/types";

type Pulse = {
  color: number;
  from: THREE.Vector3;
  to: THREE.Vector3;
  started: number;
};

const NODES = [
  { id: "upstream", label: "Upstream", x: -4.2 },
  { id: "gateway", label: "Gateway", x: -1.4 },
  { id: "sandbox", label: "Policy sandbox", x: 1.4 },
  { id: "downstream", label: "Consumer", x: 4.2 },
] as const;

function webglSupported(): boolean {
  if (typeof document === "undefined") return true;
  try {
    const probe = document.createElement("canvas");
    return Boolean(probe.getContext("webgl") || probe.getContext("webgl2"));
  } catch {
    return false;
  }
}

function pulseFor(event: LiveEvent): { color: number; from: number; to: number } | null {
  switch (event.type) {
    case "ingress.delivered":
      return { color: 0x10b981, from: 0, to: 3 };
    case "ingress.quarantined":
      return { color: 0xef4444, from: 0, to: 1 };
    case "healing.updated":
    case "approval.decided":
      return { color: 0xf59e0b, from: 1, to: 2 };
    case "transform.promoted":
    case "replay.completed":
      return { color: 0x06b6d4, from: 2, to: 3 };
    case "transform.rolled_back":
      return { color: 0xf59e0b, from: 2, to: 1 };
    default:
      return null;
  }
}

export function TopologyCanvas({ event }: { event: LiveEvent | null }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const pulseRef = useRef<((next: LiveEvent) => void) | null>(null);
  const [fallback] = useState(() => !webglSupported());

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || fallback) return;

    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: false });
    } catch {
      return;
    }
    if (!renderer.getContext()) {
      renderer.dispose();
      return;
    }

    const scene = new THREE.Scene();
    scene.background = new THREE.Color(0x050507);
    const camera = new THREE.PerspectiveCamera(42, 1, 0.1, 40);
    camera.position.set(0, 1.6, 9.2);
    camera.lookAt(0, 0, 0);

    const positions = NODES.map((node) => new THREE.Vector3(node.x, 0.2, 0));
    const dlq = new THREE.Vector3(-1.4, -1.5, 0);
    positions.push(dlq);

    const lineMaterial = new THREE.LineBasicMaterial({ color: 0x1c212b });
    const links: Array<[THREE.Vector3, THREE.Vector3]> = [
      [positions[0], positions[1]],
      [positions[1], positions[2]],
      [positions[2], positions[3]],
      [positions[1], dlq],
    ];
    for (const [from, to] of links) {
      const geometry = new THREE.BufferGeometry().setFromPoints([from, to]);
      scene.add(new THREE.Line(geometry, lineMaterial));
    }

    const nodeMaterial = new THREE.MeshBasicMaterial({ color: 0x94a3b8 });
    for (const position of positions) {
      const mesh = new THREE.Mesh(new THREE.SphereGeometry(0.16, 20, 20), nodeMaterial);
      mesh.position.copy(position);
      scene.add(mesh);
    }

    const pulses: Array<Pulse & { mesh: THREE.Mesh }> = [];
    const pulseGeometry = new THREE.SphereGeometry(0.09, 12, 12);
    pulseRef.current = (next) => {
      const spec = pulseFor(next);
      if (!spec) return;
      const from = next.type === "ingress.quarantined" ? positions[0] : positions[spec.from];
      const to = next.type === "ingress.quarantined" ? dlq : positions[spec.to];
      const mesh = new THREE.Mesh(pulseGeometry, new THREE.MeshBasicMaterial({ color: spec.color }));
      mesh.position.copy(from);
      scene.add(mesh);
      pulses.push({ color: spec.color, from: from.clone(), to: to.clone(), started: performance.now(), mesh });
    };

    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let frame = 0;
    let hidden = document.hidden;

    const resize = () => {
      const width = canvas.clientWidth || 640;
      const height = canvas.clientHeight || 280;
      renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
      renderer.setSize(width, height, false);
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
    };
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(canvas);

    const onVisibility = () => {
      hidden = document.hidden;
    };
    document.addEventListener("visibilitychange", onVisibility);

    const render = (now: number) => {
      frame = requestAnimationFrame(render);
      if (hidden) return;
      for (let index = pulses.length - 1; index >= 0; index -= 1) {
        const pulse = pulses[index];
        const elapsed = (now - pulse.started) / (reduceMotion ? 1 : 900);
        if (elapsed >= 1) {
          scene.remove(pulse.mesh);
          (pulse.mesh.material as THREE.Material).dispose();
          pulses.splice(index, 1);
          continue;
        }
        pulse.mesh.position.lerpVectors(pulse.from, pulse.to, reduceMotion ? 1 : elapsed);
      }
      renderer.render(scene, camera);
    };
    frame = requestAnimationFrame(render);

    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
      document.removeEventListener("visibilitychange", onVisibility);
      pulseRef.current = null;
      for (const pulse of pulses) {
        scene.remove(pulse.mesh);
        (pulse.mesh.material as THREE.Material).dispose();
      }
      pulseGeometry.dispose();
      lineMaterial.dispose();
      nodeMaterial.dispose();
      renderer.dispose();
    };
  }, [fallback]);

  useEffect(() => {
    if (event) pulseRef.current?.(event);
  }, [event]);

  if (fallback) {
    return (
      <div className="topology-fallback" role="img" aria-label="Topology fallback">
        <p>WebGL is unavailable. Live path:</p>
        <ol>
          <li>Upstream providers</li>
          <li>SutureHook gateway</li>
          <li>Rust policy sandbox</li>
          <li>Downstream consumer or DLQ</li>
        </ol>
        {event ? <p className="muted">Last event: {event.type}</p> : null}
      </div>
    );
  }

  return (
    <div className="topology-stage">
      <canvas ref={canvasRef} className="topology-canvas" aria-label="Live topology" />
      <ul className="topology-labels">
        {NODES.map((node) => (
          <li key={node.id}>{node.label}</li>
        ))}
        <li>DLQ</li>
      </ul>
    </div>
  );
}
