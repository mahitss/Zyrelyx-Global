import { ConsoleApp } from "@/src/components/ConsoleApp";

export default function HomePage() {
  const gatewayUrl = process.env.NEXT_PUBLIC_GATEWAY_URL ?? "";
  return <ConsoleApp gatewayUrl={gatewayUrl} />;
}
