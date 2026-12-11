import type { Metadata } from "next";
import WorkspaceFilesView from "@/features/workspace/WorkspaceFilesView";

export const metadata: Metadata = {
  title: "任务文件 · 天罚",
};

export default function WorkspacePage() {
  return <WorkspaceFilesView />;
}
