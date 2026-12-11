"use client";

import { useEffect } from "react";

export default function ConversationRedirect() {
  useEffect(() => {
    const id = new URLSearchParams(window.location.search).get("task");
    window.location.replace(id ? `/task/?id=${encodeURIComponent(id)}` : "/tasks/");
  }, []);

  return (
    <div className="wb-root" data-theme="dark">
      <div className="wb-empty" style={{ margin: "auto", paddingTop: 0 }}>
        <strong>会话已并入任务工作台</strong>
        正在跳转…
      </div>
    </div>
  );
}
