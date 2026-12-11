import type { Metadata } from "next";
import TaskWorkbenchV2 from "@/features/workbench/TaskWorkbenchV2";

export const metadata: Metadata = {
  title: "任务工作台 · 天罚",
};

export default function TaskPage() {
  return <TaskWorkbenchV2 />;
}
