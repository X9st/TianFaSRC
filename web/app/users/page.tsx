import type { Metadata } from "next";
import Users from "../../components/wb/Users";

export const metadata: Metadata = { title: "用户管理 · 天罚" };

export default function UsersPage() {
  return <Users />;
}
