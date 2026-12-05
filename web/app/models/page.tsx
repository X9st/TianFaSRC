import type { Metadata } from "next";
import Models from "../../components/wb/Models";

export const metadata: Metadata = {
  title: "模型与 Agent · 天罚",
};

export default function ModelsPage() {
  return <Models />;
}
