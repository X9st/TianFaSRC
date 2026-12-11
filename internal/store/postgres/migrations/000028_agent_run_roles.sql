-- 允许新增的规划角色写入运行记录，否则反向复盘与业务场景会静默失败。
ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS agent_runs_role_check;
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_role_check
  CHECK (role IN ('decomposer','planner','worker','counter_planner','business_logic'));
