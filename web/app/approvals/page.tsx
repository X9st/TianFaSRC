import type { Metadata } from "next";
import Approvals from "../../components/wb/Approvals";

export const metadata: Metadata = {
  title: "审批队列 · 天罚",
};

export default function ApprovalsPage() {
  return <Approvals />;
}
