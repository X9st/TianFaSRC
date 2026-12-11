import type { Metadata } from "next";
import ModelsView from "@/features/admin/ModelsView";

export const metadata: Metadata = {
  title: "模型与 Agent · 天罚",
};

export default function ModelsPage() {
  return <ModelsView />;
}
