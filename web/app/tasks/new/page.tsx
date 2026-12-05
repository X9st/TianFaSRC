import type { Metadata } from "next";
import TaskCreate from "../../../components/wb/TaskCreate";

export const metadata: Metadata = {
  title: "新建任务 · 天罚",
};

export default function TaskCreatePage() {
  return <TaskCreate />;
}
