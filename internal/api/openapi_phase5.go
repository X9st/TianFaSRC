package api

func addPhase5OpenAPI(spec map[string]any) {
	paths := spec["paths"].(map[string]any)
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	str := map[string]any{"type": "string"}
	id := map[string]any{"type": "string", "format": "uuid"}
	integer := map[string]any{"type": "integer"}
	date := map[string]any{"type": "string", "format": "date-time"}
	obj := func(required []string, properties map[string]any) map[string]any {
		return map[string]any{"type": "object", "required": required, "properties": properties}
	}
	arr := func(item any) map[string]any { return map[string]any{"type": "array", "items": item} }
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	schemas["CVSS"] = obj([]string{"version", "vector", "score"}, map[string]any{"version": str, "vector": str, "score": map[string]any{"type": "number"}})
	schemas["Traffic"] = obj([]string{"id", "task_id", "method", "url", "host", "path", "status_code", "remote_ip", "request_bytes", "response_bytes", "requested_at"}, map[string]any{"id": id, "task_id": id, "run_id": id, "intent_id": id, "tool_call_id": id, "method": str, "url": str, "host": str, "path": str, "status_code": integer, "remote_ip": str, "tls": obj(nil, nil), "request_headers": obj(nil, nil), "response_headers": obj(nil, nil), "request_sha256": str, "response_sha256": str, "request_bytes": integer, "response_bytes": integer, "request_body_bytes": integer, "response_body_bytes": integer, "request_body_sha256": str, "response_body_sha256": str, "requested_at": date, "responded_at": date})
	schemas["Finding"] = obj([]string{"id", "task_id", "node_id", "fingerprint", "title", "vulnerability_type", "location", "severity", "status", "asset_ids", "evidence_version", "version"}, map[string]any{"id": id, "task_id": id, "node_id": id, "fingerprint": str, "title": str, "vulnerability_type": str, "location": str, "severity": str, "cvss": ref("CVSS"), "status": str, "asset_ids": arr(id), "preconditions": str, "impact": str, "reproduction_steps": arr(str), "observed_result": str, "recommendation": str, "source_intent_id": id, "evidence_version": integer, "report_evidence_version": integer, "version": integer, "created_at": date, "updated_at": date})
	schemas["FactRevision"] = obj([]string{"id", "fact_id", "evidence_id", "created_at"}, map[string]any{
		"id": id, "fact_id": id, "evidence_id": id, "reason": str,
		"affected_ids": arr(id), "created_at": date,
	})
	schemas["ExplorationScore"] = obj([]string{"node_id", "score", "policy"}, map[string]any{
		"node_id": id, "kind": str, "score": integer, "policy": str, "factors": arr(obj(nil, nil)),
	})
	schemas["Experience"] = obj([]string{"id", "revision", "title", "state"}, map[string]any{
		"id": id, "revision": integer, "title": str, "tags": arr(str), "prerequisites": str,
		"steps": arr(str), "success_condition": str, "failure_condition": str,
		"auth_context": str, "scope": str, "source_task_id": id, "source_finding_id": id,
		"source_version": integer, "source_kind": str, "method_key": str, "evidence_ids": arr(id),
		"state": str, "validation_note": str, "expires_at": date, "created_at": date,
		"updated_at": date, "helpful": integer, "contradicted": integer,
	})
	schemas["Scenario"] = obj([]string{"id", "task_id", "scenario_key", "title", "state"}, map[string]any{
		"id": id, "task_id": id, "scenario_key": str, "title": str, "hypothesis": str,
		"invariant": str, "actors": arr(str), "steps": arr(str), "preconditions": arr(str),
		"basis_fact_ids": arr(id), "state": str, "review": str,
		"created_at": date, "updated_at": date,
	})
	schemas["ScenarioInput"] = obj([]string{"scenario_key", "title", "hypothesis", "invariant", "actors", "steps"}, map[string]any{
		"scenario_key": str, "title": str, "hypothesis": str, "invariant": str,
		"actors": arr(str), "steps": arr(str), "preconditions": arr(str),
		"basis_fact_ids": arr(id), "state": str, "review": str,
	})
	schemas["StrategyReview"] = obj([]string{"id", "round_token", "phase", "body", "created_at"}, map[string]any{
		"id": id, "round_token": str, "phase": str, "body": obj(nil, nil), "created_at": date,
	})
	schemas["Capability"] = obj([]string{"id", "task_id", "kind", "scope_url", "revision", "state"}, map[string]any{
		"id": id, "task_id": id, "kind": str, "context_key": str, "scope_url": str,
		"principal": str, "description": str, "evidence_id": id, "source_intent_id": id,
		"session_ref": str, "revision": integer, "state": str,
		"followup_intent_id": id, "created_at": date,
	})
	schemas["FindingReview"] = obj([]string{"id", "task_id", "finding_id", "evidence_version", "state"}, map[string]any{
		"id": id, "task_id": id, "finding_id": id, "evidence_version": integer,
		"source_intent_id": id, "review_intent_id": id,
		"state": str, "verdict": str, "baseline_id": id, "proof_id": id, "control_id": id,
		"note": str, "created_at": date, "finished_at": date,
	})
	schemas["Evidence"] = obj([]string{"binding_id", "finding_id", "snapshot_id", "role", "note", "position", "metadata", "captured_at"}, map[string]any{"binding_id": id, "finding_id": id, "snapshot_id": id, "role": str, "note": str, "position": integer, "metadata": obj(nil, nil), "request_headers": obj(nil, nil), "response_headers": obj(nil, nil), "request_sha256": str, "response_sha256": str, "screenshot_sha256": str, "captured_at": date})
	schemas["BrowserObservation"] = obj([]string{"id", "task_id", "tool_call_id", "url", "title", "captured_at"}, map[string]any{"id": id, "task_id": id, "tool_call_id": id, "url": str, "title": str, "screenshot_sha256": str, "captured_at": date})
	schemas["SourceQuote"] = obj([]string{"id", "finding_id", "snapshot_id", "path", "start_line", "end_line", "file_sha256", "excerpt_sha256", "excerpt", "note", "created_at"}, map[string]any{"id": id, "finding_id": id, "snapshot_id": id, "path": str, "start_line": integer, "end_line": integer, "file_sha256": str, "excerpt_sha256": str, "excerpt": str, "note": str, "created_at": date})
	schemas["SourceQuoteInput"] = obj([]string{"snapshot_id", "path", "start_line", "end_line"}, map[string]any{"snapshot_id": id, "path": str, "start_line": integer, "end_line": integer, "note": str})
	schemas["Artifact"] = obj([]string{"id", "task_id", "kind", "media_type", "size_bytes", "sha256", "binding_id", "role", "position"}, map[string]any{"id": id, "task_id": id, "kind": map[string]any{"type": "string", "enum": []string{"command_output", "file", "log"}}, "media_type": str, "size_bytes": integer, "sha256": str, "metadata": map[string]any{"type": "object", "additionalProperties": true}, "tool_call_id": map[string]any{"type": []string{"string", "null"}, "format": "uuid"}, "captured_at": date, "binding_id": id, "role": str, "note": str, "position": integer})
	schemas["ArtifactInput"] = obj(nil, map[string]any{"tool_call_id": map[string]any{"type": "string", "format": "uuid"}, "kind": map[string]any{"type": "string", "enum": []string{"command_output", "file", "log"}}, "media_type": str, "content_base64": str, "role": str, "note": str})
	schemas["Retest"] = obj([]string{"id", "finding_id", "task_id", "evidence_version", "scope_version", "status", "trigger", "created_at"}, map[string]any{"id": id, "finding_id": id, "task_id": id, "evidence_version": integer, "scope_version": integer, "status": str, "trigger": map[string]any{"type": "string", "enum": []string{"manual", "auto"}}, "conclusion": map[string]any{"type": []string{"string", "null"}}, "note": str, "error": str, "observations": map[string]any{"type": "object", "additionalProperties": true}, "created_at": date, "started_at": date, "completed_at": date})
	schemas["RetestCreate"] = obj(nil, map[string]any{"mode": map[string]any{"type": "string", "enum": []string{"manual", "auto"}}})
	schemas["Report"] = obj([]string{"task_id", "body", "version", "evidence_version", "current_evidence_version", "stale"}, map[string]any{"task_id": id, "body": str, "version": integer, "evidence_version": integer, "current_evidence_version": integer, "stale": map[string]any{"type": "boolean"}, "updated_at": date})
	schemas["ProxyToken"] = obj([]string{"token", "task_id", "expires_at"}, map[string]any{"token": str, "task_id": id, "expires_at": date})
	problem := map[string]any{"description": "错误", "content": map[string]any{"application/problem+json": map[string]any{"schema": ref("Problem")}}}
	response := func(schema any) map[string]any {
		return map[string]any{"description": "成功", "content": map[string]any{"application/json": map[string]any{"schema": obj([]string{"data", "meta"}, map[string]any{"data": schema, "meta": obj([]string{"request_id"}, map[string]any{"request_id": str})})}}}
	}
	param := func(name, where string) map[string]any {
		return map[string]any{"name": name, "in": where, "required": where == "path", "schema": str}
	}
	add := func(path, method, operation, summary string, result, request any, created bool, params ...any) {
		status := "200"
		if created {
			status = "201"
		}
		op := map[string]any{"operationId": operation, "summary": summary, "security": []any{map[string]any{"SessionCookie": []any{}}}, "responses": map[string]any{status: response(result), "400": problem, "401": problem, "403": problem, "404": problem, "409": problem, "422": problem, "503": problem}}
		if method != "get" {
			params = append(params, param("X-CSRF-Token", "header"))
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if request != nil {
			op["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": request}}}
		}
		item, ok := paths[path].(map[string]any)
		if !ok {
			item = map[string]any{}
			paths[path] = item
		}
		item[method] = op
	}
	addRaw := func(path, method, operation, summary, mime string, params ...any) {
		op := map[string]any{"operationId": operation, "summary": summary, "security": []any{map[string]any{"SessionCookie": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "原始内容", "content": map[string]any{mime: map[string]any{"schema": map[string]any{"type": "string", "format": "binary"}}}}, "401": problem, "403": problem, "404": problem, "503": problem}, "parameters": params}
		item, ok := paths[path].(map[string]any)
		if !ok {
			item = map[string]any{}
			paths[path] = item
		}
		item[method] = op
	}
	add("/api/v1/traffic", "get", "listTraffic", "查询流量索引", arr(ref("Traffic")), nil, false, param("task_id", "query"), param("host", "query"), param("path", "query"), param("status_code", "query"), param("after", "query"), param("before", "query"), param("body_keyword", "query"), param("min_response_bytes", "query"), param("max_response_bytes", "query"), param("cursor", "query"), param("limit", "query"))
	add("/api/v1/browser-observations", "get", "listBrowserObservations", "列出任务浏览器截图", arr(ref("BrowserObservation")), nil, false, param("task_id", "query"))
	add("/api/v1/traffic/{id}", "get", "getTraffic", "读取流量元数据", ref("Traffic"), nil, false, param("id", "path"), param("reveal", "query"))
	add("/api/v1/traffic/batch-delete", "post", "batchDeleteTraffic", "批量删除或按任务清空录制流量（不影响已绑定证据快照）", obj([]string{"deleted"}, map[string]any{"deleted": integer}), obj(nil, map[string]any{"ids": arr(id), "task_id": id}), false)
	addRaw("/api/v1/traffic/{id}/body", "get", "getTrafficBody", "校验并读取原始流量", "application/octet-stream", param("id", "path"), param("part", "query"))
	add("/api/v1/findings", "get", "listFindings", "列出漏洞", arr(ref("Finding")), nil, false, param("task_id", "query"))
	add("/api/v1/findings", "post", "createFinding", "创建漏洞草稿", ref("Finding"), obj([]string{"task_id", "title", "vulnerability_type", "location", "severity", "asset_ids"}, map[string]any{"task_id": id, "title": str, "vulnerability_type": str, "location": str, "severity": str, "cvss": ref("CVSS"), "asset_ids": arr(id), "preconditions": str, "impact": str, "reproduction_steps": arr(str), "observed_result": str, "recommendation": str, "source_intent_id": id, "source_run_id": id}), true)
	add("/api/v1/findings/{id}", "get", "getFinding", "读取漏洞", ref("Finding"), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}:confirm", "post", "confirmFinding", "证据复核后确认漏洞", ref("Finding"), obj([]string{"version"}, map[string]any{"version": integer}), false, param("id", "path"))
	add("/api/v1/findings/{id}/evidence", "get", "listEvidence", "列出有序证据", arr(ref("Evidence")), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/evidence", "post", "bindEvidence", "绑定流量或浏览器截图为不可变证据", ref("Evidence"), obj([]string{"role"}, map[string]any{"traffic_id": id, "browser_observation_id": id, "role": str, "note": str}), true, param("id", "path"))
	add("/api/v1/findings/{id}/source-quotes", "get", "listFindingSourceQuotes", "列出可校验的源码引用", arr(ref("SourceQuote")), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/source-quotes", "post", "bindFindingSourceQuote", "绑定源码行号与哈希", ref("SourceQuote"), ref("SourceQuoteInput"), true, param("id", "path"))
	add("/api/v1/evidence-bindings/{id}", "patch", "updateEvidenceBinding", "修改证据用途与说明", ref("Evidence"), obj([]string{"role", "note"}, map[string]any{"role": str, "note": str}), false, param("id", "path"))
	add("/api/v1/findings/{id}/evidence-order", "put", "reorderEvidence", "调整证据顺序", arr(ref("Evidence")), obj([]string{"binding_ids"}, map[string]any{"binding_ids": arr(id)}), false, param("id", "path"))
	add("/api/v1/findings/{id}/artifacts", "get", "listArtifacts", "列出非 HTTP 证据（命令输出、文件、日志）", arr(ref("Artifact")), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/artifacts", "post", "bindArtifact", "把工具输出或原始字节绑定为不可变证据", ref("Artifact"), ref("ArtifactInput"), true, param("id", "path"))
	addRaw("/api/v1/artifacts/{id}/body", "get", "getArtifactBody", "校验并下载非 HTTP 证据原字节", "application/octet-stream", param("id", "path"))
	addRaw("/api/v1/evidence-bindings/{id}/body", "get", "getEvidenceBody", "校验并下载证据原字节", "application/octet-stream", param("id", "path"), param("part", "query"))
	add("/api/v1/tasks/{id}/fact-revisions", "get", "listFactRevisions", "列出事实纠错记录", arr(ref("FactRevision")), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/scores", "post", "refreshScores", "重算探索评分", arr(ref("ExplorationScore")), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/scores", "get", "listScores", "列出探索评分", arr(ref("ExplorationScore")), nil, false, param("id", "path"))
	add("/api/v1/experiences", "get", "listExperiences", "列出跨任务经验", arr(ref("Experience")), nil, false)
	add("/api/v1/experiences/{id}", "put", "toggleExperience", "启停经验", obj([]string{"enabled"}, map[string]any{"enabled": map[string]any{"type": "boolean"}}), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/scenarios", "get", "listScenarios", "列出业务场景", arr(ref("Scenario")), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/scenarios", "post", "saveScenario", "登记业务场景", ref("Scenario"), ref("ScenarioInput"), false, param("id", "path"))
	add("/api/v1/tasks/{id}/strategy-reviews", "get", "listStrategyReviews", "列出反向复盘", arr(ref("StrategyReview")), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/capabilities", "get", "listCapabilities", "列出任务能力", arr(ref("Capability")), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/finding-reviews", "get", "listFindingReviews", "列出发现独立复核", arr(ref("FindingReview")), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/review", "post", "createFindingReview", "为发现创建独立复核意图", ref("FindingReview"), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/retests", "get", "listRetests", "列出复测", arr(ref("Retest")), nil, false, param("id", "path"))
	add("/api/v1/findings/{id}/retests", "post", "createRetest", "创建固定证据与范围版本的复测；mode=auto 时自动重放 proof 请求", ref("Retest"), ref("RetestCreate"), true, param("id", "path"))
	add("/api/v1/retests/{id}", "get", "getRetest", "读取复测", ref("Retest"), nil, false, param("id", "path"))
	add("/api/v1/retests/{id}:complete", "post", "completeRetest", "附验证证据并完成复测", ref("Retest"), obj([]string{"conclusion", "binding_ids"}, map[string]any{"conclusion": str, "binding_ids": arr(id), "note": str}), false, param("id", "path"))
	add("/api/v1/tasks/{id}/report", "get", "getReport", "读取报告及过期状态", ref("Report"), nil, false, param("id", "path"))
	add("/api/v1/tasks/{id}/report", "put", "updateReport", "乐观锁保存报告结论", ref("Report"), obj([]string{"body", "version", "evidence_version"}, map[string]any{"body": str, "version": integer, "evidence_version": integer}), false, param("id", "path"))
	add("/api/v1/tasks/{id}/proxy-token", "post", "issueProxyToken", "生成一小时任务代理令牌", ref("ProxyToken"), nil, true, param("id", "path"))
	addRaw("/api/v1/proxy/ca", "get", "downloadRecordingCA", "下载记录代理 CA 证书", "application/x-pem-file")
	addRaw("/api/v1/tasks/{id}/export", "get", "exportReport", "导出 Markdown、JSON 或证据 ZIP", "application/zip", param("id", "path"), param("format", "query"))
	for _, path := range []string{"/api/v1/traffic/{id}", "/api/v1/evidence-bindings/{id}"} {
		item, ok := paths[path].(map[string]any)
		if !ok {
			item = map[string]any{}
			paths[path] = item
		}
		item["delete"] = map[string]any{"operationId": map[string]string{"/api/v1/traffic/{id}": "deleteTraffic", "/api/v1/evidence-bindings/{id}": "unbindEvidence"}[path], "summary": "删除普通流量或解除证据绑定", "security": []any{map[string]any{"SessionCookie": []any{}}}, "parameters": []any{param("id", "path"), param("X-CSRF-Token", "header")}, "responses": map[string]any{"204": map[string]any{"description": "已删除"}, "401": problem, "403": problem, "404": problem, "503": problem}}
	}
}
