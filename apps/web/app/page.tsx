import { GatewayHealth } from "./components/gateway-health";

export default function HomePage() {
  const gatewayUrl = process.env.NEXT_PUBLIC_GATEWAY_URL ?? "";

  return (
    <main className="shell">
      <header className="topbar">
        <div>
          <p className="brand">SutureHook</p>
          <p className="brand-sub">Webhook contract firewall</p>
        </div>
        <GatewayHealth gatewayUrl={gatewayUrl} />
      </header>
      <section className="hero">
        <h1>Control console</h1>
        <p className="lede">
          Route policy, healing approvals, and the audit chain are operated from this console. This
          build reports gateway liveness only.
        </p>
      </section>
      <section id="topology-frame" className="frame" aria-label="Topology frame" data-canvas="unmounted">
        <div className="frame-head">
          <h2>Topology</h2>
          <p>Canvas mounts here in a later milestone.</p>
        </div>
        <div className="frame-grid" />
      </section>
    </main>
  );
}
