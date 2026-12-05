import type { Metadata } from "next";
import Workspace from "../../components/wb/Workspace";

export const metadata: Metadata = { title: "任务文件 · 天罚" };

export default function WorkspacePage() {
  return <Workspace />;
}
