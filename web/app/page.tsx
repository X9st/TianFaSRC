import type { Metadata } from "next";
import DashboardView from "@/features/dashboard/DashboardView";

export const metadata: Metadata = {
  title: "概览 · 天罚",
};

export default function HomePage() {
  return <DashboardView />;
}
