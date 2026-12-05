import type { Metadata } from "next";
import TrafficPage from "../../components/wb/Traffic";

export const metadata: Metadata = {
  title: "流量 · 天罚",
};

export default function TrafficRoute() {
  return <TrafficPage />;
}
