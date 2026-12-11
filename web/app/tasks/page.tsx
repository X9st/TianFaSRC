import type { Metadata } from "next";
import TasksListView from "@/features/tasks/TasksListView";

export const metadata: Metadata = {
  title: "挖掘任务 · 天罚",
};

export default function TasksPage() {
  return <TasksListView />;
}
