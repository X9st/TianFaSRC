import type { Metadata } from "next";
import TrafficCenterView from "@/features/traffic/TrafficCenterView";

export const metadata: Metadata = {
  title: "流量中心 · 天罚",
};

export default function TrafficPage() {
  return <TrafficCenterView />;
}
