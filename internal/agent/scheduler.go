package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/X9st/TianFaSRC/internal/experience"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/metrics"
	"github.com/X9st/TianFaSRC/internal/strategy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/jackc/pgx/v5"
)

const leaseDuration = 30 * time.Second

// IdempotentObservationSource must use key for every external side effect.
// An implementation must return the original result on a repeated key.
type IdempotentObservationSource interface {
	ObserveOnce(context.Context, string, string, string) (Observation, error)
}

type Scheduler struct {
	Engine       Engine
	Observations IdempotentObservationSource
	Tools        *tool.Dispatcher
	Logger       *slog.Logger
	OwnerID      string
	// TokenAlert is the task-level token warning line. It only raises a
	// task.token_alert event once; it never freezes or pauses anything, because
	// token spend cannot be predicted before the run. The real ceilings are the
	// task deadline and tasks.max_intents. Zero disables the alert.
	TokenAlert int64
	// MaxConcurrentRuns caps planner and worker runs across all tasks. The pool
	// is shared on purpose: a burst of concurrent runs is what trips the model
	// rate limiter, and queueing at the source is cheaper than retrying later.
	MaxConcurrentRuns int
	// RunSeconds is the per-run wall clock, ARTEX-style: a fixed server budget
	// rather than whatever the Planner estimated. Zero falls back to 1800.
	RunSeconds int
	// MaxTurns bounds model rounds per run; 0 = unlimited (ARTEX default).
	MaxTurns int
	// NotifyWebhook receives finding notifications; empty disables delivery.
	NotifyWebhook string
}

type Claim struct {
	IntentID, TaskID, OrganizationID, ActorID, RunID string
	Objective, SuccessCriteria                       string
	Attempt                                          int
	Fence                                            int64
	ObservationGeneration                            int
	SteerIDs                                         []string
	PlannerSince                                     *time.Time
	PlannerClaimedAt                                 time.Time
}

func (s Scheduler) owner() string {
	if s.OwnerID != "" {
		return s.OwnerID
	}
	return identity.NewID()
}

// Start records admission and a durable planner wake in one transaction.
func (s Scheduler) Start(ctx context.Context, orgID, actorID, taskID string, version int64) error {
	detail, err := (task.Store{Pool: s.Engine.Pool}).Get(ctx, orgID, taskID)
	if err != nil {
		return err
	}
	if detail.Task.Version != version || detail.Task.Status != "draft" || len(detail.Scope) == 0 {
		return task.ErrConflict
	}
	allowed := false
	for _, entry := range detail.Scope {
		allowed = allowed || entry.Effect == "allow"
	}
	if !allowed {
		return task.ErrInvalid
	}
	profiles, err := s.Engine.Profiles.ResolvedChain(ctx, orgID, taskID, "planner")
	if err != nil {
		return err
	}
	if len(profiles) == 0 {
		return task.ErrModelUnavailable
	}
	if _, err = s.Engine.Profiles.ActivePrompt(ctx, orgID, actorID, "worker"); err != nil {
		return err
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// A draft created before the default TTL existed (or via an older API) has
	// no deadline, which would let it run forever. Stamp one at start so every
	// running task is bounded by wall-clock time.
	tag, err := tx.Exec(ctx, `UPDATE tasks SET status='queued',version=version+1,deadline_at=COALESCE(deadline_at,now()+$4::bigint*interval '1 hour'),updated_at=now() WHERE id=$1 AND organization_id=$2 AND status='draft' AND version=$3`, taskID, orgID, version, int64(task.DefaultTaskTTL/time.Hour))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return task.ErrConflict
	}
	if _, err = tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'task.started')`, taskID); err != nil {
		return err
	}
	if err = event(ctx, tx, orgID, taskID, "task.started", map[string]any{"task_id": taskID}); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id) VALUES($1,$2,$3,'task.started','task',$4)`, identity.NewID(), orgID, actorID, taskID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Scheduler) Wake(ctx context.Context, orgID, taskID, reason string) error {
	tag, err := s.Engine.Pool.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) SELECT id,now()+interval '500 milliseconds',$3 FROM tasks WHERE id=$1 AND organization_id=$2 AND status IN ('queued','running') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=LEAST(planner_wakes.due_at,excluded.due_at),reason=excluded.reason,updated_at=now()`, taskID, orgID, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return task.ErrConflict
	}
	return nil
}

// PumpEvents consumes the outbox once per event and coalesces wakeups.
func (s Scheduler) PumpEvents(ctx context.Context, limit int) (int, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT e.id,e.task_id,e.event_type,e.payload FROM domain_events e WHERE e.task_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM event_consumptions c WHERE c.consumer_name='planner' AND c.event_id=e.id) ORDER BY e.occurred_at,e.id LIMIT $1 FOR UPDATE OF e SKIP LOCKED`, limit)
	if err != nil {
		return 0, err
	}
	type pending struct {
		id, taskID, kind string
		payload          []byte
	}
	items := []pending{}
	for rows.Next() {
		var item pending
		if err := rows.Scan(&item.id, &item.taskID, &item.kind, &item.payload); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	type reviewedFinding struct{ taskID, findingID string }
	reviewed := []reviewedFinding{}
	for _, item := range items {
		if _, err = tx.Exec(ctx, `INSERT INTO event_consumptions(consumer_name,event_id) VALUES('planner',$1) ON CONFLICT DO NOTHING`, item.id); err != nil {
			return 0, err
		}
		// Machine review updates review_state only; experience capture happens
		// exclusively after explicit human confirmation (:confirm) to prevent
		// unreviewed model self-certification from polluting cross-task memory.
		if item.kind == "finding.confirmed" {
			if _, err = tx.Exec(ctx, `INSERT INTO event_consumptions(consumer_name,event_id) VALUES('experience',$1) ON CONFLICT DO NOTHING`, item.id); err != nil {
				return 0, err
			}
			var payload struct {
				FindingID string `json:"finding_id"`
			}
			if json.Unmarshal(item.payload, &payload) == nil && payload.FindingID != "" {
				reviewed = append(reviewed, reviewedFinding{taskID: item.taskID, findingID: payload.FindingID})
			}
		}
		if !plannerTrigger(item.kind) {
			continue
		}
		if _, err = tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) SELECT id,now()+interval '500 milliseconds',$2 FROM tasks WHERE id=$1 AND status IN ('queued','running') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=LEAST(planner_wakes.due_at,excluded.due_at),reason=excluded.reason,updated_at=now()`, item.taskID, item.kind); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	for _, item := range reviewed {
		go s.captureExperience(item.taskID, item.findingID)
	}
	return len(items), nil
}

// captureExperience turns a verified finding into an experience proposal. It runs
// detached: the event pump must not block on a model call.
func (s Scheduler) captureExperience(taskID, findingID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var orgID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT organization_id FROM tasks WHERE id=$1`, taskID).Scan(&orgID); err != nil {
		return
	}
	if _, err := (experience.Store{Pool: s.Engine.Pool}).Propose(ctx, orgID, taskID, findingID); err != nil && s.Logger != nil {
		s.Logger.Warn("experience propose", "task", taskID, "finding", findingID, "error", err)
	}
}

func plannerTrigger(kind string) bool {
	return strings.HasPrefix(kind, "goal.") || strings.HasPrefix(kind, "fact.") || strings.HasPrefix(kind, "finding.") || strings.HasPrefix(kind, "egress.") || strings.HasPrefix(kind, "hint.") || kind == "todo.done" || strings.HasPrefix(kind, "intent.done") || strings.HasPrefix(kind, "intent.blocked") || kind == "intent.stopped" || kind == "intent.exhausted" || kind == "intent.reconciled" || kind == "task.resumed" || kind == "task.started"
}

func (s Scheduler) ClaimPlanner(ctx context.Context) (Claim, bool, error) {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return Claim{}, false, err
	}
	defer tx.Rollback(ctx)
	var claim Claim
	err = tx.QueryRow(ctx, `SELECT w.task_id,t.organization_id,t.created_by,w.fence+1,w.last_planned_at,now() FROM planner_wakes w JOIN tasks t ON t.id=w.task_id WHERE t.status IN ('queued','running') AND w.pending AND w.due_at<=now() AND (w.expires_at IS NULL OR w.expires_at<now()) ORDER BY w.due_at,w.task_id LIMIT 1 FOR UPDATE OF w SKIP LOCKED`).Scan(&claim.TaskID, &claim.OrganizationID, &claim.ActorID, &claim.Fence, &claim.PlannerSince, &claim.PlannerClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	_, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=false,owner_id=$2,fence=$3,expires_at=now()+interval '30 seconds',last_planned_at=$4,updated_at=now() WHERE task_id=$1`, claim.TaskID, s.owner(), claim.Fence, claim.PlannerClaimedAt)
	if err != nil {
		return Claim{}, false, err
	}
	_, err = tx.Exec(ctx, `UPDATE tasks SET status='running',version=version+1,updated_at=now() WHERE id=$1 AND status='queued'`, claim.TaskID)
	if err != nil {
		return Claim{}, false, err
	}
	return claim, true, tx.Commit(ctx)
}

func (s Scheduler) ClaimWorker(ctx context.Context) (Claim, bool, error) {
	if draining.Load() {
		return Claim{}, false, nil
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return Claim{}, false, err
	}
	defer tx.Rollback(ctx)
	var globalLimit, activeWorkers int
	if err = tx.QueryRow(ctx, `SELECT max_workers FROM scheduler_capacity WHERE singleton=true FOR UPDATE`).Scan(&globalLimit); err != nil {
		return Claim{}, false, err
	}
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM worker_leases WHERE expires_at>now()`).Scan(&activeWorkers); err != nil {
		return Claim{}, false, err
	}
	if activeWorkers >= globalLimit {
		return Claim{}, false, nil
	}
	var c Claim
	err = tx.QueryRow(ctx, `SELECT i.id,i.task_id,t.organization_id,t.created_by,i.objective,i.success_criteria,i.attempt+1,i.observation_generation
 FROM task_intents i JOIN tasks t ON t.id=i.task_id
 LEFT JOIN exploration_scores s ON s.node_id=i.id
 WHERE i.status='open' AND i.ready_at<=now() AND t.status='running' AND i.attempt<i.max_attempts
 AND (i.todo_id IS NULL OR EXISTS(SELECT 1 FROM task_todos d WHERE d.id=i.todo_id AND d.status='open'
   AND NOT EXISTS(SELECT 1 FROM unnest(d.depends_on) dep JOIN task_todos p ON p.id=dep WHERE p.status<>'done')))
 AND (t.deadline_at IS NULL OR t.deadline_at>now())
 AND (SELECT count(*) FROM worker_leases l WHERE l.task_id=t.id AND l.expires_at>now())<t.worker_limit
 ORDER BY COALESCE(t.last_worker_dispatch_at,t.created_at),
   -- Lane fairness: an occupied lane yields to an idle one, weighted so planner
   -- (60) may hold more concurrent work than business (25) and counter (15).
   (SELECT count(*) FROM task_intents x WHERE x.task_id=i.task_id AND x.authored_by=i.authored_by AND x.status IN ('leased','running'))
     * 100.0 / CASE i.authored_by WHEN 'business_logic' THEN 25 WHEN 'counter_planner' THEN 15 ELSE 60 END ASC,
   COALESCE(s.score,50) DESC,i.priority DESC,i.created_at,i.id
 LIMIT 1 FOR UPDATE OF i,t SKIP LOCKED`).Scan(&c.IntentID, &c.TaskID, &c.OrganizationID, &c.ActorID, &c.Objective, &c.SuccessCriteria, &c.Attempt, &c.ObservationGeneration)
	if errors.Is(err, pgx.ErrNoRows) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	c.RunID = identity.NewID()
	c.Fence = int64(c.Attempt)
	var promptVersion int
	var promptHash string
	err = tx.QueryRow(ctx, `SELECT p.version,p.content_hash FROM active_prompt_templates a JOIN prompt_templates p ON p.organization_id=a.organization_id AND p.role=a.role AND p.version=a.version WHERE a.organization_id=$1 AND a.role='worker'`, c.OrganizationID).Scan(&promptVersion, &promptHash)
	if errors.Is(err, pgx.ErrNoRows) {
		prompt, createErr := s.Engine.Profiles.ActivePromptTx(ctx, tx, c.OrganizationID, c.ActorID, "worker")
		if createErr != nil {
			return Claim{}, false, createErr
		}
		promptVersion, promptHash, err = prompt.Version, prompt.ContentHash, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key,attempt) VALUES($1,$2,$3,$4,'worker','running',$5,$6,$7,$8)`, c.RunID, c.OrganizationID, c.TaskID, c.IntentID, promptVersion, promptHash, fmt.Sprintf("task/%s/intent/%s/attempt/%d", c.TaskID, c.IntentID, c.Attempt), c.Attempt)
	if err != nil {
		return Claim{}, false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO worker_run_budgets(run_id,organization_id,task_id,intent_id,max_model_rounds,max_tool_calls,max_tokens,max_seconds,reason) SELECT $1,$2,$3,$4,
		CASE WHEN budget_model_rounds = 0 THEN 0 ELSE LEAST(GREATEST(budget_model_rounds,1),500) END,
		CASE WHEN budget_tool_calls = 0 THEN 0 ELSE LEAST(GREATEST(budget_tool_calls,1),5000) END,
		budget_tokens,
		LEAST(GREATEST(budget_seconds,15),86400),
		budget_reason
		FROM task_intents WHERE id=$4`, c.RunID, c.OrganizationID, c.TaskID, c.IntentID)
	if err != nil {
		return Claim{}, false, err
	}
	// ARTEX-style: the server fixes the per-run budget (run_seconds/max_turns),
	// the Planner's estimate is advisory only. An under-estimate (300s) used to
	// cut runs mid-probe, which is what the operator kept hitting.
	if _, err = tx.Exec(ctx, `UPDATE worker_run_budgets SET max_model_rounds=$3,max_tool_calls=0,max_tokens=0,max_seconds=GREATEST(max_seconds,$2) WHERE run_id=$1`, c.RunID, s.runSeconds(), s.maxTurns()); err != nil {
		return Claim{}, false, err
	}
	if c.Attempt >= 2 {
		fallback := defaultBudget(5, c.Attempt).WithFloor()
		_, err = tx.Exec(ctx, `UPDATE worker_run_budgets SET max_model_rounds=$2,max_tool_calls=$3,max_tokens=$4,max_seconds=$5,reason=$6 WHERE run_id=$1 AND reason IN ('系统保守默认值','高优先级方向的系统默认值')`, c.RunID, fallback.ModelRounds, fallback.ToolCalls, fallback.Tokens, fallback.Seconds, fallback.Reason)
		if err != nil {
			return Claim{}, false, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE task_intents SET status='leased',attempt=$2,last_dispatched_at=now(),updated_at=now(),blocking_reason=NULL WHERE id=$1`, c.IntentID, c.Attempt)
	if err != nil {
		return Claim{}, false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE tasks SET last_worker_dispatch_at=now() WHERE id=$1`, c.TaskID); err != nil {
		return Claim{}, false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO worker_leases(intent_id,task_id,run_id,owner_id,fence,attempt,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+interval '30 seconds')`, c.IntentID, c.TaskID, c.RunID, s.owner(), c.Fence, c.Attempt)
	if err != nil {
		return Claim{}, false, err
	}
	if err = event(ctx, tx, c.OrganizationID, c.TaskID, "intent.leased", map[string]any{"intent_id": c.IntentID, "run_id": c.RunID, "attempt": c.Attempt}); err != nil {
		return Claim{}, false, err
	}
	return c, true, tx.Commit(ctx)
}

func (s Scheduler) Renew(ctx context.Context, c Claim) (bool, error) {
	tag, err := s.Engine.Pool.Exec(ctx, `UPDATE worker_leases SET heartbeat_at=now(),expires_at=now()+interval '30 seconds' WHERE intent_id=$1 AND run_id=$2 AND fence=$3 AND expires_at>now()`, c.IntentID, c.RunID, c.Fence)
	return tag.RowsAffected() == 1, err
}

// draining stops new claims during a graceful shutdown; in-flight workers keep
// their context and finish (or are cut) before the process exits.
var draining atomic.Bool

// BeginDrain tells the scheduler to stop claiming new work.
func BeginDrain() { draining.Store(true) }

// Drain waits for in-flight Worker runs, then interrupts whatever is left and
// puts its intent back to open WITHOUT consuming an attempt: a deploy is not a
// failed exploration.
func (s Scheduler) Drain(ctx context.Context, grace time.Duration) (int, error) {
	draining.Store(true)
	deadline := time.Now().Add(grace)
	for {
		var running int
		if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_runs WHERE role='worker' AND status='running'`).Scan(&running); err != nil {
			return 0, err
		}
		if running == 0 {
			// No worker left, but a planner round left over from before the
			// deploy still has to be cut and re-pended.
			return s.interruptRunning(ctx)
		}
		if time.Now().After(deadline) {
			return s.interruptRunning(ctx)
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

type drainedRun struct {
	runID, taskID, intentID, orgID string
}

func (s Scheduler) interruptRunning(ctx context.Context) (int, error) {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	// Advisory and planner rounds are cheap to redo, but leaving them "running"
	// after a deploy poisons the stats and blocks the next planner wake. Cut them
	// first and re-pend the wake; the round simply runs again.
	advisory, err := tx.Exec(ctx, `UPDATE agent_runs SET status='interrupted',error_class='shutdown',completed_at=now()
WHERE role IN ('planner','counter_planner','business_logic') AND status='running'`)
	if err != nil {
		return 0, err
	}
	if advisory.RowsAffected() > 0 {
		metrics.Default.Inc("worker_drained_total", map[string]string{"reason": "shutdown_advisory"})
		if _, err := tx.Exec(ctx, `UPDATE planner_wakes w SET pending=true,owner_id=NULL,expires_at=NULL,due_at=now(),reason='shutdown.drain',updated_at=now()
FROM tasks t WHERE w.task_id=t.id AND w.owner_id IS NOT NULL`); err != nil {
			return 0, err
		}
	}
	rows, err := tx.Query(ctx, `UPDATE agent_runs SET status='interrupted',error_class='shutdown',completed_at=now() WHERE role='worker' AND status='running' RETURNING id,task_id,intent_id,organization_id`)
	if err != nil {
		return 0, err
	}
	drained := []drainedRun{}
	for rows.Next() {
		var item drainedRun
		if err := rows.Scan(&item.runID, &item.taskID, &item.intentID, &item.orgID); err != nil {
			rows.Close()
			return 0, err
		}
		drained = append(drained, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for range drained {
		metrics.Default.Inc("worker_drained_total", map[string]string{"reason": "shutdown"})
	}
	if err := s.requeueDrained(ctx, tx, drained, "shutdown.drain", "进程关闭，方向回到待领取且不计尝试"); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(drained) + int(advisory.RowsAffected()), nil
}

// RecoverBootRuns cleans up after a crash: any Worker run that started before
// this process booted cannot still be running. The lease may still look valid
// (the previous process died without releasing it), so Reconciliation alone
// leaves these rows "running" until the TTL. Single-instance assumption.
func (s Scheduler) RecoverBootRuns(ctx context.Context, bootedAt time.Time) (int, error) {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	// Planner/advisory rounds orphaned by the restart: mark them and re-pend the
	// wake so the round is regenerated instead of showing as a stuck run.
	if _, err := tx.Exec(ctx, `UPDATE agent_runs SET status='interrupted',error_class='restart',completed_at=now() WHERE role IN ('planner','counter_planner','business_logic') AND status='running' AND started_at < $1`, bootedAt); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE planner_wakes w SET pending=true,owner_id=NULL,expires_at=NULL,due_at=now(),reason='restart.recover',updated_at=now()
FROM tasks t WHERE w.task_id=t.id AND (w.owner_id IS NOT NULL OR w.expires_at<now())`); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `UPDATE agent_runs SET status='interrupted',error_class='restart',completed_at=now() WHERE role='worker' AND status='running' AND started_at < $1 RETURNING id,task_id,intent_id,organization_id`, bootedAt)
	if err != nil {
		return 0, err
	}
	orphans := []drainedRun{}
	for rows.Next() {
		var item drainedRun
		if err := rows.Scan(&item.runID, &item.taskID, &item.intentID, &item.orgID); err != nil {
			rows.Close()
			return 0, err
		}
		orphans = append(orphans, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for range orphans {
		metrics.Default.Inc("worker_drained_total", map[string]string{"reason": "restart"})
	}
	if err := s.requeueDrained(ctx, tx, orphans, "restart.recover", "进程重启前的方向回到待领取且不计尝试"); err != nil {
		return 0, err
	}
	return len(orphans), tx.Commit(ctx)
}

func (s Scheduler) requeueDrained(ctx context.Context, tx pgx.Tx, drained []drainedRun, wakeReason, note string) error {
	for _, item := range drained {
		if _, err := tx.Exec(ctx, `UPDATE task_intents SET status='open',blocking_reason=NULL,updated_at=now() WHERE id=$1 AND status IN ('running','leased')`, item.intentID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE exploration_nodes SET state='open',updated_at=now() WHERE id=$1 AND kind='intent' AND state='running'`, item.intentID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM worker_leases WHERE run_id=$1`, item.runID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tool_calls SET status='failed',error_class='process_interrupted',summary='进程退出，执行结果未确认；恢复后重试',completed_at=now() WHERE run_id=$1 AND status IN ('running','queued','policy_check')`, item.runID); err != nil {
			return err
		}
		if err := event(ctx, tx, item.orgID, item.taskID, "worker.drained", map[string]any{"run_id": item.runID, "intent_id": item.intentID, "reason": note}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),$2) ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now(),reason=$2,owner_id=NULL,expires_at=NULL,updated_at=now()`, item.taskID, wakeReason); err != nil {
			return err
		}
	}
	return nil
}

// runSeconds is the per-run wall clock (ARTEX run_seconds), independent of the
// Planner's estimate: an under-estimate used to cut runs at 300s.
func (s Scheduler) runSeconds() int {
	if s.RunSeconds >= 60 {
		return s.RunSeconds
	}
	return 1800
}

// maxTurns is 0 (unlimited) unless configured.
func (s Scheduler) maxTurns() int {
	if s.MaxTurns > 0 {
		return s.MaxTurns
	}
	return 0
}

func (s Scheduler) RunWorker(ctx context.Context, c Claim) (err error) {
	start := time.Now()
	defer func() {
		status := "ok"
		if err != nil {
			status = "error"
		}
		metrics.Default.Inc("worker_runs_total", map[string]string{"status": status})
		metrics.Default.ObserveSeconds("worker_run_seconds", time.Since(start).Seconds(), nil)
	}()
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan struct{})
	go func() {
		ticker := time.NewTicker(leaseDuration / 3)
		defer ticker.Stop()
		defer close(finished)
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				ok, err := s.Renew(workerCtx, c)
				if err != nil || !ok {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-finished }()
	startTx, err := s.Engine.Pool.Begin(workerCtx)
	if err != nil {
		return err
	}
	tag, err := startTx.Exec(workerCtx, `UPDATE task_intents SET status='running',updated_at=now() WHERE id=$1 AND status='leased' AND EXISTS(SELECT 1 FROM worker_leases WHERE intent_id=$1 AND run_id=$2 AND fence=$3 AND expires_at>now())`, c.IntentID, c.RunID, c.Fence)
	if err != nil {
		_ = startTx.Rollback(workerCtx)
		return err
	}
	if tag.RowsAffected() != 1 {
		_ = startTx.Rollback(workerCtx)
		return task.ErrConflict
	}
	if err = event(workerCtx, startTx, c.OrganizationID, c.TaskID, "intent.running", map[string]any{"intent_id": c.IntentID, "run_id": c.RunID}); err != nil {
		_ = startTx.Rollback(workerCtx)
		return err
	}
	if err = startTx.Commit(workerCtx); err != nil {
		return err
	}
	// The shell sandbox is started now, in parallel with the first model round:
	// the first bash.run then finds it ready instead of paying 2-5 seconds of
	// container start on the critical path.
	if s.Tools != nil && strings.TrimSpace(s.Tools.Sandbox.Image) != "" {
		warm := c
		go func() {
			warmCtx, warmCancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer warmCancel()
			if err := s.Tools.WarmSandbox(warmCtx, warm.OrganizationID, warm.ActorID, warm.TaskID, warm.IntentID, warm.RunID); err != nil {
				slog.Warn("sandbox warm failed", "task", warm.TaskID, "run", warm.RunID, "error", err)
			}
		}()
	}
	var taskStatus string
	if err := s.Engine.Pool.QueryRow(workerCtx, `SELECT status FROM tasks WHERE id=$1`, c.TaskID).Scan(&taskStatus); err != nil {
		return err
	}
	if taskStatus == "paused" || taskStatus == "cancelled" {
		return s.FinishWorker(workerCtx, c, "paused", "任务已暂停", nil)
	}
	if s.Observations == nil {
		if s.Tools != nil {
			return s.runWorkerTools(workerCtx, c)
		}
		return s.FinishWorker(workerCtx, c, "blocked", "等待受控工具配置后验证", nil)
	}
	obs, err := s.observe(workerCtx, c)
	if err != nil {
		return s.FinishWorker(workerCtx, c, "blocked", err.Error(), nil)
	}
	if !obs.Confirmed || obs.ToolCallID == "" || strings.TrimSpace(obs.Summary) == "" {
		return s.FinishWorker(workerCtx, c, "blocked", "真实工具未返回可验证的结果", nil)
	}
	if err = s.Engine.Pool.QueryRow(workerCtx, `SELECT status FROM tasks WHERE id=$1`, c.TaskID).Scan(&taskStatus); err != nil {
		return err
	}
	if taskStatus == "paused" || taskStatus == "cancelled" {
		return s.FinishWorker(workerCtx, c, "paused", "任务已暂停", nil)
	}
	if reason, err := s.deadlineReached(workerCtx, c.TaskID); err != nil {
		return err
	} else if reason != "" {
		return s.FinishWorker(workerCtx, c, "exhausted", reason, &obs)
	}
	if ok, err := s.Renew(workerCtx, c); err != nil {
		return err
	} else if !ok {
		return task.ErrConflict
	}
	steer, steerIDs, err := s.pendingSteers(workerCtx, c)
	if err != nil {
		return err
	}
	c.SteerIDs = steerIDs
	history, err := s.SearchTraces(workerCtx, c.OrganizationID, c.TaskID, "", c.RunID, 20)
	if err != nil {
		return err
	}
	contextValue, _ := json.Marshal(map[string]any{"intent": c, "steer": steer, "other_worker_traces": history})
	_, err = s.Engine.runRoleOn(workerCtx, c.OrganizationID, c.ActorID, c.TaskID, c.IntentID, "worker", string(contextValue), obs.Summary, c.RunID)
	if err != nil {
		var blocked *llm.BlockedError
		if errors.As(err, &blocked) {
			return s.FinishWorker(workerCtx, c, "blocked", blocked.Reason, nil)
		}
		return s.FinishWorker(workerCtx, c, "blocked", err.Error(), nil)
	}
	if reason, err := s.deadlineReached(workerCtx, c.TaskID); err != nil {
		return err
	} else if reason != "" {
		return s.FinishWorker(workerCtx, c, "exhausted", reason, &obs)
	}
	return s.FinishWorker(workerCtx, c, "done", "", &obs)
}

func (s Scheduler) deadlineReached(ctx context.Context, taskID string) (string, error) {
	var reason string
	err := s.Engine.Pool.QueryRow(ctx, `SELECT CASE WHEN deadline_at<=now() THEN '任务截止时间已到' ELSE '' END FROM tasks WHERE id=$1`, taskID).Scan(&reason)
	return reason, err
}

func (s Scheduler) observe(ctx context.Context, c Claim) (Observation, error) {
	key := fmt.Sprintf("intent/%s/observation/%d", c.IntentID, c.ObservationGeneration)
	reserveTx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return Observation{}, err
	}
	inserted, err := reserveTx.Exec(ctx, `INSERT INTO worker_observations(intent_id,generation,idempotency_key,state) VALUES($1,$2,$3,'reserved') ON CONFLICT(intent_id,generation) DO NOTHING`, c.IntentID, c.ObservationGeneration, key)
	if err != nil {
		_ = reserveTx.Rollback(ctx)
		return Observation{}, err
	}
	if inserted.RowsAffected() == 1 {
		if _, chargeErr := reserveTx.Exec(ctx, `UPDATE task_budgets SET tool_calls=tool_calls+1,updated_at=now() WHERE task_id=$1`, c.TaskID); chargeErr != nil {
			_ = reserveTx.Rollback(ctx)
			return Observation{}, chargeErr
		}
		if err = event(ctx, reserveTx, c.OrganizationID, c.TaskID, "worker.observation_requested", map[string]any{"intent_id": c.IntentID, "generation": c.ObservationGeneration}); err != nil {
			_ = reserveTx.Rollback(ctx)
			return Observation{}, err
		}
	}
	if err = reserveTx.Commit(ctx); err != nil {
		return Observation{}, err
	}
	var state string
	var summary, toolID *string
	var confirmed bool
	err = s.Engine.Pool.QueryRow(ctx, `SELECT state,summary,tool_call_id,confirmed FROM worker_observations WHERE intent_id=$1 AND generation=$2`, c.IntentID, c.ObservationGeneration).Scan(&state, &summary, &toolID, &confirmed)
	if err != nil {
		return Observation{}, err
	}
	if state == "succeeded" && summary != nil && toolID != nil {
		return Observation{Summary: *summary, ToolCallID: *toolID, Confirmed: confirmed}, nil
	}
	obs, err := s.Observations.ObserveOnce(ctx, c.TaskID, c.IntentID, key)
	if err != nil {
		return Observation{}, err
	}
	if !obs.Confirmed || obs.ToolCallID == "" || strings.TrimSpace(obs.Summary) == "" {
		return Observation{}, task.ErrInvalid
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return Observation{}, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE worker_observations SET state='succeeded',summary=$3,tool_call_id=$4,confirmed=$5,updated_at=now() WHERE intent_id=$1 AND generation=$2 AND state='reserved'`, c.IntentID, c.ObservationGeneration, obs.Summary, obs.ToolCallID, obs.Confirmed)
	if err != nil {
		return Observation{}, err
	}
	if tag.RowsAffected() == 1 {
		if err = event(ctx, tx, c.OrganizationID, c.TaskID, "worker.observation_recorded", map[string]any{"intent_id": c.IntentID, "generation": c.ObservationGeneration, "tool_call_id": obs.ToolCallID}); err != nil {
			return Observation{}, err
		}
	} else {
		if err = tx.QueryRow(ctx, `SELECT summary,tool_call_id,confirmed FROM worker_observations WHERE intent_id=$1 AND generation=$2 AND state='succeeded'`, c.IntentID, c.ObservationGeneration).Scan(&obs.Summary, &obs.ToolCallID, &obs.Confirmed); err != nil {
			return Observation{}, err
		}
	}
	return obs, tx.Commit(ctx)
}

func (s Scheduler) pendingSteers(ctx context.Context, c Claim) ([]string, []string, error) {
	rows, err := s.Engine.Pool.Query(ctx, `SELECT id,message FROM worker_steers WHERE intent_id=$1 AND consumed_at IS NULL ORDER BY created_at,id`, c.IntentID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	messages := []string{}
	ids := []string{}
	for rows.Next() {
		var message, id string
		if err := rows.Scan(&id, &message); err != nil {
			return nil, nil, err
		}
		messages = append(messages, message)
		ids = append(ids, id)
	}
	return messages, ids, rows.Err()
}

// FinishWorker fences writes against a lost lease. The fact and terminal state
// commit together, so a restarted worker cannot duplicate a graph result.
func (s Scheduler) FinishWorker(ctx context.Context, c Claim, status, reason string, obs *Observation) error {
	var facts []Observation
	if obs != nil {
		facts = []Observation{*obs}
	}
	return s.FinishWorkerWithFacts(ctx, c, status, reason, facts)
}

// FinishWorkerWithFacts records every verified observation of the run. A run
// that issued baseline, probe and control requests must not collapse them into
// the last response alone.
func (s Scheduler) FinishWorkerWithFacts(ctx context.Context, c Claim, status, reason string, facts []Observation) error {
	return s.FinishWorkerWithConclusion(ctx, c, status, reason, facts, "")
}

// FinishWorkerWithConclusion also persists a short conclusion produced by the
// settlement round. Without it an exhausted run only records fact_count, so a
// worker that hit its budget mid-verification leaves no readable verdict.
func (s Scheduler) FinishWorkerWithConclusion(ctx context.Context, c Claim, status, reason string, facts []Observation, summary string, settled ...bool) error {
	if status != "done" && status != "blocked" && status != "exhausted" && status != "paused" && status != "stopped" {
		return task.ErrInvalid
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var taskStatus string
	err = tx.QueryRow(ctx, `SELECT t.status FROM tasks t JOIN worker_leases l ON l.task_id=t.id WHERE l.intent_id=$1 AND l.run_id=$2 AND l.fence=$3 AND l.expires_at>now() FOR UPDATE OF t,l`, c.IntentID, c.RunID, c.Fence).Scan(&taskStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return task.ErrConflict
	}
	if err != nil {
		return err
	}
	if taskStatus == "paused" {
		status, reason, facts = "paused", "任务已暂停", nil
	} else if taskStatus == "cancelled" {
		status, reason, facts = "stopped", "任务已取消", nil
	}
	if status == "done" && len(facts) == 0 {
		return task.ErrInvalid
	}
	terminal := classifyTerminal(status, reason)
	// A review that runs out of budget twice is not going to succeed on a third
	// try with the same inputs: retire it so the task can finish instead of
	// waiting on a pending review forever.
	if status == "exhausted" || status == "blocked" {
		if _, retireErr := tx.Exec(ctx, `UPDATE finding_reviews SET attempts=attempts+1 WHERE source_intent_id=$1 AND state='pending'`, c.IntentID); retireErr != nil {
			return retireErr
		}
		if _, retireErr := tx.Exec(ctx, `UPDATE finding_reviews SET state='unverifiable' WHERE source_intent_id=$1 AND state='pending' AND attempts>=2`, c.IntentID); retireErr != nil {
			return retireErr
		}
	}
	seen := map[string]bool{}
	recorded := 0
	for _, obs := range facts {
		if !obs.Confirmed || strings.TrimSpace(obs.Summary) == "" || obs.ToolCallID == "" || seen[obs.ToolCallID] {
			continue
		}
		seen[obs.ToolCallID] = true
		factID := identity.NewID()
		detail, confidence, polarity := obs.Detail, obs.Confidence, obs.Polarity
		if strings.TrimSpace(polarity) == "" {
			polarity = "observed"
		}
		if confidence <= 0 {
			confidence = 0.5
		}
		if existing := existingFact(ctx, tx, c.TaskID, polarity, obs.Summary); existing != "" {
			// A reconfirmed fact is still a durable fact: without recording it
			// here, a done run whose only observation matched an earlier fact was
			// rejected as "done with zero facts".
			if err = reconfirmFact(ctx, tx, c.TaskID, c.IntentID, existing); err != nil {
				return err
			}
			recorded++
			continue
		}
		_, err = tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,detail,confidence,polarity,source_intent_id,run_id,tool_call_id) VALUES($1,$2,'fact','confirmed',$3,$4,$5,$6,$7,$8,$9)`, factID, c.TaskID, obs.Summary, strings.TrimSpace(detail), confidence, polarity, c.IntentID, c.RunID, obs.ToolCallID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'yields')`, c.TaskID, c.IntentID, factID); err != nil {
			return err
		}
		if err = event(ctx, tx, c.OrganizationID, c.TaskID, "fact.created", map[string]any{"fact_id": factID, "intent_id": c.IntentID, "run_id": c.RunID}); err != nil {
			return err
		}
		recorded++
	}
	if status == "done" && recorded == 0 {
		return task.ErrInvalid
	}
	if status == "exhausted" {
		settlement := map[string]any{"status": "exhausted", "reason": reason, "partial_observation": recorded > 0, "fact_count": recorded}
		if strings.TrimSpace(summary) != "" {
			settlement["summary"] = strings.TrimSpace(summary)
		}
		encoded, _ := json.Marshal(settlement)
		if _, err = tx.Exec(ctx, `INSERT INTO agent_messages(id,run_id,ordinal,role,trust_level,content) SELECT $1,$2,COALESCE(max(ordinal)+1,0),'assistant','trusted',$3 FROM agent_messages WHERE run_id=$2`, identity.NewID(), c.RunID, string(encoded)); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE task_intents SET status=$2,blocking_reason=NULLIF($3,''),terminal_reason=$4,updated_at=now() WHERE id=$1`, c.IntentID, status, reason, terminal)
	if err != nil {
		return err
	}
	// A provider rejection is our side failing, not the direction's verdict:
	// refund the attempt and back off, capped so a permanently broken model does
	// not spin the direction forever. Past the cap the block stands and the
	// direction retires like any other.
	if status == "blocked" && strings.HasPrefix(reason, providerReasonPrefix) {
		if _, err = tx.Exec(ctx, `UPDATE task_intents SET infra_retries=infra_retries+1,
			attempt=GREATEST(attempt-1,0), ready_at=now() + (interval '30 seconds' * LEAST(infra_retries+1,4))
			WHERE id=$1 AND infra_retries < 3`, c.IntentID); err != nil {
			return err
		}
	}
	if status == "done" {
		if _, err = tx.Exec(ctx, `UPDATE task_todos SET status='done',updated_at=now() WHERE intent_id=$1 AND status='open'`, c.IntentID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE exploration_nodes SET state=$2,updated_at=now() WHERE id=$1`, c.IntentID, status)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE agent_runs SET status=CASE WHEN $2='done' THEN 'succeeded' ELSE $2 END,error_class=NULLIF($3,''),completed_at=now() WHERE id=$1`, c.RunID, status, reason)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE worker_steers SET consumed_run_id=$2,consumed_at=now() WHERE id=ANY($1::uuid[]) AND consumed_at IS NULL`, c.SteerIDs, c.RunID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM worker_leases WHERE intent_id=$1`, c.IntentID)
	if err != nil {
		return err
	}
	if err = event(ctx, tx, c.OrganizationID, c.TaskID, "intent."+status, map[string]any{"intent_id": c.IntentID, "attempt": c.Attempt, "reason": reason}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// The run is terminal; its disposable shell container has nothing left to
	// do. Stopping it here keeps idle sandboxes from living out their TTL.
	if s.Tools != nil {
		s.Tools.StopSandbox(context.WithoutCancel(ctx), c.RunID)
	}
	return nil
}

// Reconcile expires abandoned leases and preserves old runs for audit.
func (s Scheduler) Reconcile(ctx context.Context) (int, error) {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT l.intent_id,l.run_id,l.task_id,i.attempt,i.max_attempts,i.infra_retries,t.organization_id,t.status FROM worker_leases l JOIN task_intents i ON i.id=l.intent_id JOIN tasks t ON t.id=l.task_id WHERE l.expires_at<now() FOR UPDATE OF t,l SKIP LOCKED`)
	if err != nil {
		return 0, err
	}
	type expired struct {
		intentID, runID, taskID, orgID, taskStatus string
		attempt, max, infraRetries                 int
	}
	items := []expired{}
	for rows.Next() {
		var x expired
		if err := rows.Scan(&x.intentID, &x.runID, &x.taskID, &x.attempt, &x.max, &x.infraRetries, &x.orgID, &x.taskStatus); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	// Runs whose lease just expired (or that were orphaned by a restart) leave
	// a disposable shell container behind; Reconcile tears them down after the
	// database transition commits.
	stoppedRuns := []string{}
	for _, x := range items {
		status, reason, terminal := "open", "租约到期，等待重新领取", ""
		// A restart kills the run, not the direction. Refund the attempt a few
		// times so a deploy does not retire work the target never rejected; past
		// the cap the death is treated as a real dead end.
		if x.attempt >= x.max && x.infraRetries < infraRetryCap {
			if _, err = tx.Exec(ctx, `UPDATE task_intents SET infra_retries=infra_retries+1,attempt=GREATEST(attempt-1,0),ready_at=now()+interval '30 seconds' WHERE id=$1`, x.intentID); err != nil {
				return 0, err
			}
			reason = fmt.Sprintf("进程中断，已退还第 %d 次重试额度", x.infraRetries+1)
		} else if x.attempt >= x.max {
			// The run kept dying before it could report; that is an interrupted
			// direction, not a blocked target.
			status, reason, terminal = "blocked", "已达到最大重试次数；请检查运行记录后人工重试", TerminalInterrupted
		} else if x.taskStatus == "paused" {
			status, reason, terminal = "paused", "任务已暂停", TerminalPaused
		} else if x.taskStatus == "cancelled" {
			status, reason, terminal = "stopped", "任务已取消", TerminalStopped
		}
		if _, err = tx.Exec(ctx, `UPDATE task_intents SET status=$2,blocking_reason=$3,terminal_reason=$4,updated_at=now() WHERE id=$1`, x.intentID, status, reason, terminal); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `UPDATE exploration_nodes SET state=$2,updated_at=now() WHERE id=$1`, x.intentID, status); err != nil {
			return 0, err
		}
		var stoppedRun string
		if err := tx.QueryRow(ctx, `UPDATE agent_runs SET status='interrupted',error_class='lease_expired',completed_at=now() WHERE id=$1 AND status='running' RETURNING id`, x.runID).Scan(&stoppedRun); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if stoppedRun != "" {
			stoppedRuns = append(stoppedRuns, stoppedRun)
		}
		if _, err = tx.Exec(ctx, `DELETE FROM worker_leases WHERE intent_id=$1`, x.intentID); err != nil {
			return 0, err
		}
		if err = event(ctx, tx, x.orgID, x.taskID, "intent.reconciled", map[string]any{"intent_id": x.intentID, "status": status, "reason": reason}); err != nil {
			return 0, err
		}
	}
	plannerRows, err := tx.Query(ctx, `UPDATE planner_wakes w SET pending=true,owner_id=NULL,expires_at=NULL,fence=w.fence+1,due_at=now(),reason='lease_expired',updated_at=now() FROM tasks t WHERE w.task_id=t.id AND w.expires_at<now() RETURNING w.task_id,t.organization_id`)
	if err != nil {
		return 0, err
	}
	type expiredPlanner struct{ taskID, orgID string }
	planners := []expiredPlanner{}
	for plannerRows.Next() {
		var x expiredPlanner
		if err := plannerRows.Scan(&x.taskID, &x.orgID); err != nil {
			plannerRows.Close()
			return 0, err
		}
		planners = append(planners, x)
	}
	err = plannerRows.Err()
	plannerRows.Close()
	if err != nil {
		return 0, err
	}
	for _, x := range planners {
		if err := event(ctx, tx, x.orgID, x.taskID, "planner.reconciled", map[string]any{"reason": "规划租约到期，等待重新领取"}); err != nil {
			return 0, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE task_intents i SET status='stopped',stop_reason='目标已达成，停止未派发方向',updated_at=now()
  FROM task_goals g WHERE g.id=i.goal_id AND g.state<>'open' AND i.status IN ('open','leased','blocked')`); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) SELECT t.id,now(),'reconciliation' FROM tasks t WHERE t.status IN ('queued','running') AND NOT EXISTS(SELECT 1 FROM planner_wakes w WHERE w.task_id=t.id) ON CONFLICT DO NOTHING`); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE planner_wakes w SET pending=true,due_at=now(),reason='heartbeat',updated_at=now() FROM tasks t WHERE w.task_id=t.id AND t.status='running' AND NOT w.pending AND w.expires_at IS NULL AND w.updated_at<now()-interval '5 minutes' AND EXISTS(SELECT 1 FROM task_goals g WHERE g.task_id=t.id AND g.state='open')`); err != nil {
		return 0, err
	}
	orphanRows, err := tx.Query(ctx, `UPDATE agent_runs r SET status='interrupted',error_class='orphaned_after_restart',completed_at=now() WHERE r.status='running' AND r.started_at<now()-interval '30 seconds'
  AND NOT EXISTS(SELECT 1 FROM worker_leases l WHERE l.run_id=r.id AND l.expires_at>now())
  AND NOT EXISTS(SELECT 1 FROM planner_wakes w WHERE w.task_id=r.task_id AND w.expires_at>now())
  AND (r.role NOT IN ('counter_planner','business_logic') OR r.started_at<now()-interval '5 minutes')
RETURNING r.id`)
	if err != nil {
		return 0, err
	}
	for orphanRows.Next() {
		var runID string
		if err := orphanRows.Scan(&runID); err != nil {
			orphanRows.Close()
			return 0, err
		}
		stoppedRuns = append(stoppedRuns, runID)
	}
	if err := orphanRows.Err(); err != nil {
		orphanRows.Close()
		return 0, err
	}
	orphanRows.Close()
	toolRows, err := tx.Query(ctx, `UPDATE tool_calls c SET status='failed',error_class='process_interrupted',summary='进程中断，执行结果未确认；请使用新的调用重试',completed_at=now() WHERE c.status='running' AND c.started_at<now()-interval '30 seconds' AND NOT EXISTS(SELECT 1 FROM worker_leases l WHERE l.run_id=c.run_id AND l.expires_at>now()) RETURNING c.id,c.task_id,c.organization_id`)
	if err != nil {
		return 0, err
	}
	type interruptedTool struct{ id, taskID, orgID string }
	interruptedTools := []interruptedTool{}
	for toolRows.Next() {
		var x interruptedTool
		if err := toolRows.Scan(&x.id, &x.taskID, &x.orgID); err != nil {
			toolRows.Close()
			return 0, err
		}
		interruptedTools = append(interruptedTools, x)
	}
	err = toolRows.Err()
	toolRows.Close()
	if err != nil {
		return 0, err
	}
	for _, x := range interruptedTools {
		if err := event(ctx, tx, x.orgID, x.taskID, "tool.reconciled", map[string]any{"tool_call_id": x.id, "status": "failed", "reason": "进程中断，执行结果未确认"}); err != nil {
			return 0, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE llm_attempts a SET status='failed',error_class='process_interrupted',completed_at=now() FROM agent_runs r WHERE a.run_id=r.id AND a.status='running' AND r.status IN ('interrupted','stopped','paused','blocked','failed')`); err != nil {
		return 0, err
	}
	// A deadline used to pause the task outright, which left it half-finished:
	// paused intents, no terminal verdict, and a human had to decide what to do.
	// It now enters settling instead — stop new directions, close directions that
	// never started, let in-flight runs finish on their own (workers already check
	// the deadline at every round boundary), run one last planning round to judge
	// the goals, then land on completed or timeout.
	type cappedTask struct{ taskID, orgID, cause string }
	settleRows, err := tx.Query(ctx, `UPDATE tasks SET settling_at=now(),version=version+1,updated_at=now() WHERE status='running' AND settling_at IS NULL AND deadline_at IS NOT NULL AND deadline_at<=now() RETURNING id,organization_id`)
	if err != nil {
		return 0, err
	}
	settling := []cappedTask{}
	for settleRows.Next() {
		var x cappedTask
		if err = settleRows.Scan(&x.taskID, &x.orgID); err != nil {
			settleRows.Close()
			return 0, err
		}
		settling = append(settling, x)
	}
	err = settleRows.Err()
	settleRows.Close()
	if err != nil {
		return 0, err
	}
	for _, x := range settling {
		// Directions that never started are closed: there is no time left to run
		// them, and leaving them open would keep the task from ever finishing.
		// In-flight runs are left alone so they can write back what they found.
		if _, err = tx.Exec(ctx, `UPDATE task_intents SET status='stopped',stop_reason='任务截止时间已到，方向未开始执行',terminal_reason='timeout',updated_at=now() WHERE task_id=$1 AND status IN ('open','leased')`, x.taskID); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `UPDATE exploration_nodes SET state='stopped',updated_at=now() WHERE task_id=$1 AND kind='intent' AND state='open'`, x.taskID); err != nil {
			return 0, err
		}
		// One last planning round: it may prove goals, but insertIntents refuses
		// new directions while settling is set.
		if _, err = tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'task.deadline') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now(),reason='task.deadline',owner_id=NULL,expires_at=NULL,updated_at=now()`, x.taskID); err != nil {
			return 0, err
		}
		if err = event(ctx, tx, x.orgID, x.taskID, "task.settling", map[string]any{"reason": "任务截止时间已到：停止派发新方向，等在跑方向收尾后判定目标", "cause": "deadline"}); err != nil {
			return 0, err
		}
	}
	// pgx allows one open result set per transaction, so the settle rows are
	// fully drained before the alert query starts.
	alerted := []cappedTask{}
	if s.TokenAlert > 0 {
		alertRows, alertErr := tx.Query(ctx, `UPDATE tasks t SET token_alerted=true,version=version+1,updated_at=now() WHERE t.status='running' AND NOT t.token_alerted AND EXISTS(SELECT 1 FROM task_budgets b WHERE b.task_id=t.id AND b.input_tokens+b.output_tokens>=$1) RETURNING t.id,t.organization_id`, s.TokenAlert)
		if alertErr != nil {
			return 0, alertErr
		}
		for alertRows.Next() {
			var x cappedTask
			if err = alertRows.Scan(&x.taskID, &x.orgID); err != nil {
				alertRows.Close()
				return 0, err
			}
			alerted = append(alerted, x)
		}
		err = alertRows.Err()
		alertRows.Close()
		if err != nil {
			return 0, err
		}
	}
	for _, x := range alerted {
		if err = event(ctx, tx, x.orgID, x.taskID, "task.token_alert", map[string]any{"reason": "任务累计 Token 越过告警线；任务继续运行，由截止时间与方向数封顶", "cause": "token_alert", "threshold": s.TokenAlert}); err != nil {
			return 0, err
		}
	}
	// Finalize a settled task once the tail has drained: nothing is running, no
	// direction is left open, and the last planning round has had its window. The
	// 20-minute hard limit covers a planner that never comes back.
	// Only worker and planner runs block shutdown: advisory roles (counter review,
	// business scenarios) start detached and must never hold a finished task open.
	// The wake row is deliberately not used as the marker: Reconcile re-creates a
	// pending wake for every running task, so "no pending wake" is never true.
	finalRows, err := tx.Query(ctx, `UPDATE tasks t SET status=CASE WHEN EXISTS(SELECT 1 FROM task_goals g WHERE g.task_id=t.id AND g.state='open') THEN 'timeout' ELSE 'completed' END,version=version+1,updated_at=now()
WHERE t.status='running' AND t.settling_at IS NOT NULL AND (
  (t.settling_at<=now()-interval '2 minutes'
    AND NOT EXISTS(SELECT 1 FROM agent_runs r WHERE r.task_id=t.id AND r.status='running' AND r.role IN ('worker','planner'))
    AND NOT EXISTS(SELECT 1 FROM task_intents i WHERE i.task_id=t.id AND i.status IN ('open','leased','running','paused')))
  OR t.settling_at<=now()-interval '20 minutes') RETURNING t.id,t.organization_id,status`)
	if err != nil {
		return 0, err
	}
	type settledTask struct{ taskID, orgID, status string }
	settled := []settledTask{}
	for finalRows.Next() {
		var x settledTask
		if err = finalRows.Scan(&x.taskID, &x.orgID, &x.status); err != nil {
			finalRows.Close()
			return 0, err
		}
		settled = append(settled, x)
	}
	err = finalRows.Err()
	finalRows.Close()
	if err != nil {
		return 0, err
	}
	for _, x := range settled {
		if _, err = tx.Exec(ctx, `UPDATE task_intents SET status='stopped',stop_reason='任务截止时间已到',terminal_reason='timeout',updated_at=now() WHERE task_id=$1 AND status IN ('open','leased','running','paused')`, x.taskID); err != nil {
			return 0, err
		}
		// A review that never ran cannot be left pending: the task would never
		// be able to finish, and the finding would show "under review" forever.
		if _, err = tx.Exec(ctx, `UPDATE finding_reviews SET state='unverifiable',finished_at=now() WHERE task_id=$1 AND state IN ('pending','running')`, x.taskID); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=false,owner_id=NULL,expires_at=NULL,updated_at=now() WHERE task_id=$1`, x.taskID); err != nil {
			return 0, err
		}
		if err = event(ctx, tx, x.orgID, x.taskID, "task.settled", map[string]any{"status": x.status, "reason": "截止时间到，已收尾并落终态"}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	for _, runID := range stoppedRuns {
		if s.Tools != nil {
			s.Tools.StopSandbox(context.WithoutCancel(ctx), runID)
		}
	}
	// Backstop: reconcile every leftover sandbox whose run is no longer live.
	// Pause, operator stop and restart paths only touch the database.
	if s.Tools != nil {
		active := map[string]bool{}
		if rows, err := s.Engine.Pool.Query(ctx, `SELECT id FROM agent_runs WHERE status='running'`); err == nil {
			for rows.Next() {
				var runID string
				if rows.Scan(&runID) == nil {
					active[runID] = true
				}
			}
			rows.Close()
		}
		sweepCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if stopped := s.Tools.ReapSandboxes(sweepCtx, active); stopped > 0 {
			slog.Info("reaped stale sandboxes", "count", stopped)
		}
		cancel()
	}
	return len(items), nil
}

func (s Scheduler) RunPlanner(ctx context.Context, c Claim) (err error) {
	start := time.Now()
	defer func() {
		status := "ok"
		if err != nil {
			status = "error"
		}
		metrics.Default.Inc("planner_rounds_total", map[string]string{"status": status})
		metrics.Default.ObserveSeconds("planner_round_seconds", time.Since(start).Seconds(), nil)
	}()
	plannerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(leaseDuration / 3)
		defer ticker.Stop()
		for {
			select {
			case <-plannerCtx.Done():
				return
			case <-ticker.C:
				tag, err := s.Engine.Pool.Exec(plannerCtx, `UPDATE planner_wakes SET expires_at=now()+interval '30 seconds' WHERE task_id=$1 AND fence=$2 AND expires_at>now()`, c.TaskID, c.Fence)
				if err != nil || tag.RowsAffected() != 1 {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-finished }()
	detail, err := (task.Store{Pool: s.Engine.Pool}).Get(plannerCtx, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	if detail.Task.Status != "running" {
		return nil
	}
	// A task created from a brief has no goals yet. Derive them before the
	// "no open goals" check below, otherwise that check would mark the task
	// completed before the planner ever runs.
	var goalCount int
	if err := s.Engine.Pool.QueryRow(plannerCtx, `SELECT count(*) FROM task_goals WHERE task_id=$1`, c.TaskID).Scan(&goalCount); err != nil {
		return err
	}
	if goalCount == 0 {
		derived, err := s.Engine.deriveGoals(plannerCtx, c.OrganizationID, c.ActorID, c.TaskID, detail)
		if err != nil {
			return err
		}
		detail.Goals = derived
	}
	var activeGoals int
	if err := s.Engine.Pool.QueryRow(plannerCtx, `SELECT count(*) FROM task_goals WHERE task_id=$1 AND state='open'`, c.TaskID).Scan(&activeGoals); err != nil {
		return err
	}
	if activeGoals == 0 {
		// A task with an unverified finding is not done: completing here would
		// abandon the review that decides whether the finding is real.
		_, err := s.Engine.Pool.Exec(plannerCtx, `UPDATE tasks SET status='completed',version=version+1,updated_at=now() WHERE id=$1 AND status='running' AND NOT EXISTS(SELECT 1 FROM task_intents WHERE task_id=$1 AND status IN ('open','leased','running','paused')) AND NOT EXISTS(SELECT 1 FROM finding_reviews WHERE task_id=$1 AND state='pending')`, c.TaskID)
		return err
	}
	intents, err := s.Engine.ListIntents(plannerCtx, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	var directions string
	if len(intents) == 0 {
		input, _ := json.Marshal(map[string]any{"task": detail.Task, "goals": detail.Goals, "scope": detail.Scope, "constraints": detail.Constraints})
		directions, err = s.Engine.runRole(plannerCtx, c.OrganizationID, c.ActorID, c.TaskID, "", "decomposer", string(input), "")
		if err != nil {
			return err
		}
		if err = validateDirections(directions, detail.Goals); err != nil {
			return err
		}
	}
	graph, err := (task.Store{Pool: s.Engine.Pool}).Graph(plannerCtx, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	todos, err := s.ListTodos(plannerCtx, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	triggerEvents, err := s.plannerEvents(plannerCtx, c)
	if err != nil {
		return err
	}
	workerBudgets, err := ListWorkerBudgets(plannerCtx, s.Engine.Pool, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	if len(workerBudgets) > 30 {
		workerBudgets = workerBudgets[:30]
	}
	var activeWorkers int
	if err = s.Engine.Pool.QueryRow(plannerCtx, `SELECT count(*) FROM worker_leases WHERE task_id=$1 AND expires_at>now()`, c.TaskID).Scan(&activeWorkers); err != nil {
		return err
	}
	gaps, err := coverageGaps(plannerCtx, s.Engine.Pool, c.OrganizationID, c.TaskID)
	if err != nil {
		return err
	}
	planHint := planningHint(trimPlanningDescription(detail.Task.Description))
	leads, leadErr := openLeads(plannerCtx, s.Engine.Pool, c.TaskID)
	if leadErr != nil {
		return leadErr
	}
	delivered, deliverErr := (experience.Store{Pool: s.Engine.Pool}).Deliver(plannerCtx, c.OrganizationID, c.TaskID, "", "planning")
	if deliverErr != nil && s.Logger != nil {
		s.Logger.Warn("experience deliver", "task", c.TaskID, "error", deliverErr)
	}
	// Weak negatives: an observation whose detail carries a tentative reading.
	// They are not conclusions, but the planner should see them as "worth
	// retrying with a different method" rather than losing the signal entirely.
	weakRows, weakErr := s.Engine.Pool.Query(plannerCtx, `SELECT id::text,summary,COALESCE(detail,'') FROM exploration_nodes
WHERE task_id=$1 AND kind='fact' AND polarity='observed'
  AND (detail ~ '试探|疑似|可能|大概|看起来|不确定|仅试|尚未|不排除')
ORDER BY created_at DESC LIMIT 8`, c.TaskID)
	weak := []map[string]string{}
	if weakErr == nil {
		for weakRows.Next() {
			var id, summary, detail string
			if weakRows.Scan(&id, &summary, &detail) == nil {
				weak = append(weak, map[string]string{"id": id, "summary": summary, "detail": detail})
			}
		}
		weakRows.Close()
	}
	hints := s.recentHints(plannerCtx, c.TaskID)
	var frozen, settling bool
	var intentCount, maxIntents int
	_ = s.Engine.Pool.QueryRow(plannerCtx, `SELECT t.exploration_frozen,t.max_intents,(t.settling_at IS NOT NULL),(SELECT count(*) FROM task_intents i WHERE i.task_id=t.id) FROM tasks t WHERE t.id=$1`, c.TaskID).Scan(&frozen, &maxIntents, &settling, &intentCount)
	if maxIntents <= 0 {
		maxIntents = task.DefaultMaxIntents
	}
	methodObjectives := []string{}
	for _, intent := range intents {
		methodObjectives = append(methodObjectives, intent.Objective)
	}
	for _, node := range graph.Nodes {
		methodObjectives = append(methodObjectives, node.Summary)
	}
	methodology := inferMethodology(extractMethodology(directions), methodObjectives)
	input, _ := json.Marshal(map[string]any{"experiences": delivered, "task": detail.Task, "goals": detail.Goals, "scope": detail.Scope, "constraints": detail.Constraints, "graph": compactGraph(graph, 80), "intents": intents, "todos": todos, "decomposer_output": directions, "trigger_events": triggerEvents, "worker_budgets": workerBudgets, "available_worker_slots": detail.Task.WorkerLimit - activeWorkers, "budget_policy": budgetPolicy(), "coverage_gaps": gaps, "coverage_note": coverageHint(gaps), "planning_note": planHint, "open_leads": leads, "lead_rule": leadRule, "terminal_hint": terminalHintFor(intents), "contract_hint": contractHint, "exploration_frozen": frozen, "final_round": settling, "final_hint": finalRoundHint(settling), "intent_budget": map[string]any{"used": intentCount, "max": maxIntents, "rule": "方向数达到 max 后，只允许输出 proofs/stops/steers/lead_decisions；新的 intent 会被运行时拒绝"}, "weak_negatives": weak, "hints": hints, "methodology": methodology, "methodology_note": methodologyHint(methodology)})
	plan, err := s.Engine.runPlanner(plannerCtx, c.OrganizationID, c.ActorID, c.TaskID, string(input))
	if err != nil {
		return err
	}
	// Review, scenarios and scoring are advisory: run them detached with their
	// own deadline so a slow model never blocks the planning round or burns the
	// planner lease. A failure only leaves the previous advisory state.
	counterDirections := make([]string, 0, len(intents))
	for _, intent := range intents {
		counterDirections = append(counterDirections, intent.Objective)
	}
	go func(detail task.Detail, directions []string) {
		adviceCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		// Calibration is pure SQL and must not wait behind slow model calls.
		s.Engine.runCalibration(adviceCtx, c.OrganizationID, c.ActorID, c.TaskID, detail)
		s.Engine.runCounterReview(adviceCtx, c.OrganizationID, c.ActorID, c.TaskID, detail, directions)
		s.Engine.runBusinessScenarios(adviceCtx, c.OrganizationID, c.ActorID, c.TaskID, detail)
		_ = (strategy.Store{Pool: s.Engine.Pool}).Refresh(adviceCtx, c.OrganizationID, c.TaskID)
	}(detail, counterDirections)
	var stillRunning bool
	if err := s.Engine.Pool.QueryRow(plannerCtx, `SELECT EXISTS(SELECT 1 FROM tasks t JOIN planner_wakes w ON w.task_id=t.id WHERE t.id=$1 AND t.status='running' AND w.fence=$2 AND w.expires_at>now())`, c.TaskID, c.Fence).Scan(&stillRunning); err != nil {
		return err
	}
	if !stillRunning {
		return task.ErrConflict
	}
	if frozen {
		// Token budget exhausted: keep judging goals, stop opening new directions.
		return nil
	}
	_, err = s.Engine.insertIntents(plannerCtx, c.OrganizationID, c.TaskID, plan, detail.Task.WorkerLimit)
	return err
}

func (s Scheduler) plannerEvents(ctx context.Context, c Claim) ([]map[string]any, error) {
	rows, err := s.Engine.Pool.Query(ctx, `SELECT event_type,payload,occurred_at FROM domain_events WHERE task_id=$1 AND ($2::timestamptz IS NULL OR occurred_at>$2) AND occurred_at<=$3 ORDER BY occurred_at,id`, c.TaskID, c.PlannerSince, c.PlannerClaimedAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var kind string
		var payload json.RawMessage
		var at time.Time
		if err = rows.Scan(&kind, &payload, &at); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"type": kind, "payload": payload, "at": at})
	}
	return items, rows.Err()
}

const (
	maxPlannerFailures   = 5
	maxPlannerIdleRounds = 6
)

func (s Scheduler) FinishPlanner(ctx context.Context, c Claim, runErr error) error {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var taskStatus string
	var failures, idle int
	err = tx.QueryRow(ctx, `SELECT t.status,w.consecutive_failures,w.idle_rounds FROM planner_wakes w JOIN tasks t ON t.id=w.task_id WHERE w.task_id=$1 AND w.fence=$2 FOR UPDATE OF w,t`, c.TaskID, c.Fence).Scan(&taskStatus, &failures, &idle)
	if errors.Is(err, pgx.ErrNoRows) {
		return task.ErrConflict
	}
	if err != nil {
		return err
	}
	if taskStatus != "running" {
		// A user command or another terminal state won the race. Release the
		// planner without counting a failure against the task.
		if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET owner_id=NULL,expires_at=NULL,updated_at=now() WHERE task_id=$1`, c.TaskID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if runErr != nil {
		failures++
		reason := runErr.Error()
		if failures >= maxPlannerFailures {
			if err = autoPauseTask(ctx, tx, c.OrganizationID, c.TaskID, fmt.Sprintf("规划连续失败 %d 次：%s", failures, reason)); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=false,consecutive_failures=$2,idle_rounds=0,last_error=$3,owner_id=NULL,expires_at=NULL,last_planned_at=$4,updated_at=now() WHERE task_id=$1`, c.TaskID, failures, reason, c.PlannerClaimedAt); err != nil {
				return err
			}
			if err = event(ctx, tx, c.OrganizationID, c.TaskID, "agent.planning_blocked", map[string]any{"reason": reason, "auto_paused": true, "consecutive_failures": failures}); err != nil {
				return err
			}
		} else {
			wait := backoffSeconds(failures, 10, 300)
			if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=true,due_at=now()+make_interval(secs=>$2),consecutive_failures=$3,idle_rounds=0,last_error=$4,owner_id=NULL,expires_at=NULL,last_planned_at=$5,updated_at=now() WHERE task_id=$1`, c.TaskID, wait, failures, reason, c.PlannerClaimedAt); err != nil {
				return err
			}
			if err = event(ctx, tx, c.OrganizationID, c.TaskID, "agent.planning_blocked", map[string]any{"reason": reason, "retry_in_seconds": wait, "consecutive_failures": failures}); err != nil {
				return err
			}
		}
		return tx.Commit(ctx)
	}
	progress, err := plannerProgress(ctx, tx, c)
	if err != nil {
		return err
	}
	if progress {
		// Do not clear pending here. The planner claim already set it to false;
		// any true value comes from an event that arrived during this run and
		// must survive, otherwise the task idles until the five-minute
		// heartbeat. P0 (docs/experiments/2026-11-30-p0-unknown-lab.md) lost a
		// wakeup this way when both workers blocked mid-planning.
		if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET consecutive_failures=0,idle_rounds=0,last_error='',owner_id=NULL,expires_at=NULL,last_planned_at=$2,updated_at=now() WHERE task_id=$1`, c.TaskID, c.PlannerClaimedAt); err != nil {
			return err
		}
		if err = event(ctx, tx, c.OrganizationID, c.TaskID, "planner.round_completed", map[string]any{"task_id": c.TaskID, "fence": c.Fence}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	idle++
	active, err := plannerHasActiveWork(ctx, tx, c.TaskID)
	if err != nil {
		return err
	}
	if active {
		if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=true,due_at=now()+interval '5 minutes',consecutive_failures=0,idle_rounds=$2,last_error=$3,owner_id=NULL,expires_at=NULL,last_planned_at=$4,updated_at=now() WHERE task_id=$1`, c.TaskID, idle, "等待运行中的 Worker", c.PlannerClaimedAt); err != nil {
			return err
		}
		if err = event(ctx, tx, c.OrganizationID, c.TaskID, "agent.planning_blocked", map[string]any{"reason": "等待运行中的 Worker 返回观察", "retry_in_seconds": 300, "idle_rounds": idle}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if idle >= maxPlannerIdleRounds {
		if err = autoPauseTask(ctx, tx, c.OrganizationID, c.TaskID, fmt.Sprintf("连续 %d 轮规划没有产生新方向或证据", idle)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=false,consecutive_failures=0,idle_rounds=$2,last_error=$3,owner_id=NULL,expires_at=NULL,last_planned_at=$4,updated_at=now() WHERE task_id=$1`, c.TaskID, idle, "规划无进展", c.PlannerClaimedAt); err != nil {
			return err
		}
		if err = event(ctx, tx, c.OrganizationID, c.TaskID, "agent.planning_blocked", map[string]any{"reason": "连续多轮规划没有产生新方向或证据", "auto_paused": true, "idle_rounds": idle}); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	wait := backoffSeconds(idle, 60, 1800)
	if _, err = tx.Exec(ctx, `UPDATE planner_wakes SET pending=true,due_at=now()+make_interval(secs=>$2),consecutive_failures=0,idle_rounds=$3,last_error=$4,owner_id=NULL,expires_at=NULL,last_planned_at=$5,updated_at=now() WHERE task_id=$1`, c.TaskID, wait, idle, "规划无进展", c.PlannerClaimedAt); err != nil {
		return err
	}
	if err = event(ctx, tx, c.OrganizationID, c.TaskID, "agent.planning_blocked", map[string]any{"reason": "规划没有产生新方向或证据", "retry_in_seconds": wait, "idle_rounds": idle}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func backoffSeconds(round, base, maximum int) int {
	if round < 1 {
		round = 1
	}
	seconds := base
	for i := 1; i < round; i++ {
		seconds *= 2
		if seconds >= maximum {
			return maximum
		}
	}
	return seconds
}

func autoPauseTask(ctx context.Context, tx pgx.Tx, orgID, taskID, reason string) error {
	tag, err := tx.Exec(ctx, `UPDATE tasks SET status='paused',version=version+1,updated_at=now() WHERE id=$1 AND organization_id=$2 AND status IN ('queued','running')`, taskID, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE task_intents SET status='paused',updated_at=now() WHERE task_id=$1 AND status='open'`, taskID); err != nil {
		return err
	}
	return event(ctx, tx, orgID, taskID, "task.auto_paused", map[string]any{"reason": reason})
}

func plannerProgress(ctx context.Context, tx pgx.Tx, c Claim) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM domain_events WHERE task_id=$1 AND occurred_at>=$2 AND event_type=ANY($3))`, c.TaskID, c.PlannerClaimedAt, []string{"intent.created", "fact.created", "goal.proven", "todo.done", "intent.done", "finding.created", "worker.budget_adjusted", "intent.steered", "intent.stopped", "evidence.bound"}).Scan(&exists)
	return exists, err
}

func plannerHasActiveWork(ctx context.Context, tx pgx.Tx, taskID string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM task_intents WHERE task_id=$1 AND status IN ('leased','running')) OR EXISTS(SELECT 1 FROM worker_leases l WHERE l.task_id=$1 AND l.expires_at>now())`, taskID).Scan(&exists)
	return exists, err
}

// Run polls durable work; multiple processes may run it against one database.
func (s Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	limit := s.MaxConcurrentRuns
	if limit <= 0 {
		limit = 2
	}
	sem := make(chan struct{}, limit)
	lastMaintenance := time.Time{}
	lastCold := time.Time{}
	var coldRunning atomic.Bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if time.Since(lastMaintenance) >= time.Second {
			_, _ = s.Reconcile(ctx)
			s.drainNotifications(ctx)
			_, _ = s.PumpEvents(ctx, 100)
			lastMaintenance = time.Now()
		}
		// Cold digests are pure CPU plus one query; keeping them off the request
		// path is the whole point, and a guard stops a slow pass from stacking.
		if time.Since(lastCold) >= 30*time.Second && coldRunning.CompareAndSwap(false, true) {
			lastCold = time.Now()
			go func() {
				defer coldRunning.Store(false)
				if _, err := s.CompactCold(ctx); err != nil && s.Logger != nil {
					s.Logger.Warn("cold compaction", "error", err)
				}
			}()
		}
		if len(sem) < cap(sem) {
			if c, ok, err := s.ClaimPlanner(ctx); err == nil && ok {
				sem <- struct{}{}
				go func() {
					defer func() { <-sem }()
					err := s.RunPlanner(ctx, c)
					if finishErr := s.FinishPlanner(context.Background(), c, err); finishErr != nil && s.Logger != nil {
						s.Logger.Error("finish planner", "error", finishErr)
					}
				}()
			} else if err != nil && s.Logger != nil {
				s.Logger.Error("claim planner", "error", err)
			}
		}
		for len(sem) < cap(sem) {
			c, ok, err := s.ClaimWorker(ctx)
			if err != nil {
				if s.Logger != nil {
					s.Logger.Error("claim worker", "error", err)
				}
				break
			}
			if !ok {
				break
			}
			sem <- struct{}{}
			go func() {
				defer func() { <-sem }()
				if err := s.RunWorker(ctx, c); err != nil && s.Logger != nil {
					s.Logger.Error("run worker", "error", err)
				}
			}()
		}
	}
}

// contractHint tells the planner what a validation contract is. Without it the
// model emits prose objectives and the contract stays empty, so the ranking
// penalty applies to every direction and means nothing.
const contractHint = "每个 intent 请附 contract：surface=要验证的接口/页面/参数；action=具体动作（如读取列表、替换对象 id、重放请求）；invariant=期望成立的不变量（如 owner 必须等于当前身份）；identity_context=用哪个身份。surface 与 action 必填，缺失的方向会被降低优先级。"

// infraRetryCap bounds how often an infrastructure failure may hand the direction
// its attempt back. Beyond it the death counts as real, so a run that keeps
// dying cannot loop forever.
const infraRetryCap = 3
