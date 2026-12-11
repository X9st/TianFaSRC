import type { Metadata } from "next";
import ToolsView from "@/features/admin/ToolsView";

export const metadata: Metadata = {
  title: "工具与 Skill · 天罚",
};

export default function ToolsPage() {
  return <ToolsView />;
}
