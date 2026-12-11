import type { Metadata } from "next";
import AssetsView from "@/features/assets/AssetsView";

export const metadata: Metadata = {
  title: "资产库 · 天罚",
};

export default function AssetsPage() {
  return <AssetsView />;
}
