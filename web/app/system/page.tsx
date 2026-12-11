import type { Metadata } from "next";
import SystemView from "@/features/admin/SystemView";

export const metadata: Metadata = {
  title: "策略与审计 · 天罚",
};

export default function SystemPage() {
  return <SystemView />;
}
