-- Native tool calling: persist the assistant tool_calls and the tool result
-- linkage so a resumed run can replay the conversation in provider wire format.
ALTER TABLE agent_messages
  ADD COLUMN tool_calls JSONB NOT NULL DEFAULT '[]'::jsonb,
  ADD COLUMN tool_call_id TEXT NOT NULL DEFAULT '',
  ADD COLUMN tool_name TEXT NOT NULL DEFAULT '';

CREATE INDEX agent_messages_tool_call_idx ON agent_messages(run_id, tool_call_id)
  WHERE tool_call_id <> '';
