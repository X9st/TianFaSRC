import type { Metadata } from "next";
import TaskCreateView from "@/features/tasks/TaskCreateView";

export const metadata: Metadata = {
  title: "新建任务 · 天罚",
};

export default function NewTaskPage() {
  return <TaskCreateView />;
}
