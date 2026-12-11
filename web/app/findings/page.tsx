import type { Metadata } from "next";
import FindingsView from "@/features/findings/FindingsView";

export const metadata: Metadata = {
  title: "漏洞与证据 · 天罚",
};

export default function FindingsPage() {
  return <FindingsView />;
}
