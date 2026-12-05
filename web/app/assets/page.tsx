import type { Metadata } from "next";
import Assets from "../../components/wb/Assets";

export const metadata: Metadata = {
  title: "资产库 · 天罚",
};

export default function AssetsPage() {
  return <Assets />;
}
