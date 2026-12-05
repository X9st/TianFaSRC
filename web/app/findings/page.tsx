"use client";

import { useEffect, useState } from "react";
import Findings from "../../components/wb/Findings";
import FindingsShell from "../../components/wb/FindingsShell";
import { api, type Task } from "../../lib/api";

export default function FindingsPage() {
  const [taskId, setTaskId] = useState("");

  useEffect(() => {
    const fromQuery = new URLSearchParams(window.location.search).get("task") || "";
    if (fromQuery) {
      setTaskId(fromQuery);
      return;
    }
    api<Task[]>("/tasks")
      .then((list) => {
        const first = list[0];
        if (!first) return;
        setTaskId(first.id);
        window.history.replaceState({}, "", `/findings/?task=${encodeURIComponent(first.id)}`);
      })
      .catch(() => {
        /* Findings renders its own error state. */
      });
  }, []);

  return (
    <FindingsShell>
      <Findings taskId={taskId} onTaskChange={setTaskId} />
    </FindingsShell>
  );
}
