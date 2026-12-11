import type { Metadata } from "next";
import LoginView from "@/features/auth/LoginView";

export const metadata: Metadata = {
  title: "登录 · 天罚",
};

export default function LoginPage() {
  return <LoginView />;
}
