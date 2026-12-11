import type { Metadata } from "next";
import UsersView from "@/features/admin/UsersView";

export const metadata: Metadata = {
  title: "用户管理 · 天罚",
};

export default function UsersPage() {
  return <UsersView />;
}
