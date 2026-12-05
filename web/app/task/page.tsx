import type { Metadata } from "next";
import TaskWorkbench from "../../components/wb/TaskWorkbench";

export const metadata: Metadata = {
  title: "任务工作台 · 天罚",
};

export default function TaskPage() {
  return <TaskWorkbench />;
}
