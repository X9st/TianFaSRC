import type { Metadata } from "next";
import TasksList from "../../components/wb/TasksList";

export const metadata: Metadata = {
  title: "挖掘任务 · 天罚",
};

export default function TasksPage() {
  return <TasksList />;
}
