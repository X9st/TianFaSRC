package business

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Scenario is one falsifiable business hypothesis: a role, a state transition
// and an invariant that must hold. It is not evidence — only an observed fact
// can move it to supported or refuted.
type Scenario struct {
	ID            string    `json:"id"`
	TaskID        string    `json:"task_id"`
	ScenarioKey   string    `json:"scenario_key"`
	Title         string    `json:"title"`
	Hypothesis    string    `json:"hypothesis"`
	Invariant     string    `json:"invariant"`
	Actors        []string  `json:"actors"`
	Steps         []string  `json:"steps"`
	Preconditions []string  `json:"preconditions"`
	BasisFactIDs  []string  `json:"basis_fact_ids"`
	State         string    `json:"state"`
	Review        string    `json:"review"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Input struct {
	ScenarioKey   string   `json:"scenario_key"`
	Title         string   `json:"title"`
	Hypothesis    string   `json:"hypothesis"`
	Invariant     string   `json:"invariant"`
	Actors        []string `json:"actors"`
	Steps         []string `json:"steps"`
	Preconditions []string `json:"preconditions,omitempty"`
	BasisFactIDs  []string `json:"basis_fact_ids,omitempty"`
	State         string   `json:"state,omitempty"`
	Review        string   `json:"review,omitempty"`
}

type Store struct {
	Pool *pgxpool.Pool
}

var states = map[string]bool{
	"hypothesis": true, "needs_evidence": true, "supported": true, "refuted": true,
}

func cleanList(values []string, max int, maxLen int) []string {
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if len(value) > maxLen {
			value = value[:maxLen]
		}
		out = append(out, value)
		if len(out) >= max {
			break
		}
	}
	return out
}

// Save upserts a scenario. Moving it to supported or refuted requires at least
// one confirmed fact from this task; a hypothesis can be recorded without one.
func (s Store) Save(ctx context.Context, orgID, taskID string, input Input) (Scenario, error) {
	input.ScenarioKey = strings.TrimSpace(input.ScenarioKey)
	input.Title = strings.TrimSpace(input.Title)
	input.Hypothesis = strings.TrimSpace(input.Hypothesis)
	input.Invariant = strings.TrimSpace(input.Invariant)
	if input.ScenarioKey == "" || len(input.ScenarioKey) > 120 ||
		input.Title == "" || len(input.Title) > 500 ||
		input.Hypothesis == "" || len(input.Hypothesis) > 2000 ||
		input.Invariant == "" || len(input.Invariant) > 2000 {
		return Scenario{}, fmt.Errorf("%w: scenario_key/title/hypothesis/invariant required", task.ErrInvalid)
	}
	state := strings.TrimSpace(input.State)
	if state == "" {
		state = "hypothesis"
	}
	if !states[state] {
		return Scenario{}, fmt.Errorf("%w: state must be hypothesis/needs_evidence/supported/refuted", task.ErrInvalid)
	}
	actors := cleanList(input.Actors, 12, 500)
	steps := cleanList(input.Steps, 20, 1200)
	if len(actors) == 0 || len(steps) == 0 {
		return Scenario{}, fmt.Errorf("%w: actors and steps required", task.ErrInvalid)
	}
	preconditions := cleanList(input.Preconditions, 20, 500)
	basis := []string{}
	for _, id := range input.BasisFactIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			basis = append(basis, id)
		}
		if len(basis) >= 20 {
			break
		}
	}
	if state == "supported" || state == "refuted" {
		if len(basis) == 0 {
			return Scenario{}, fmt.Errorf("%w: supported/refuted require observed facts in basis_fact_ids", task.ErrInvalid)
		}
		for _, id := range basis {
			var kind, factState string
			err := s.Pool.QueryRow(ctx, `SELECT kind,state FROM exploration_nodes WHERE id=$1 AND task_id=$2`, id, taskID).Scan(&kind, &factState)
			if errors.Is(err, pgx.ErrNoRows) {
				return Scenario{}, fmt.Errorf("%w: fact %s not found in task", task.ErrInvalid, id)
			}
			if err != nil {
				return Scenario{}, err
			}
			if kind != "fact" || factState != "confirmed" {
				return Scenario{}, fmt.Errorf("%w: basis %s must be a confirmed fact", task.ErrInvalid, id)
			}
		}
	}
	review := strings.TrimSpace(input.Review)
	if len(review) > 2000 {
		review = review[:2000]
	}

	id := identity.NewID()
	var item Scenario
	err := s.Pool.QueryRow(ctx, `INSERT INTO business_scenarios
(id,organization_id,task_id,scenario_key,title,hypothesis,invariant,actors,steps,preconditions,basis_fact_ids,state,review)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT(task_id,scenario_key) DO UPDATE SET
  title=EXCLUDED.title,hypothesis=EXCLUDED.hypothesis,invariant=EXCLUDED.invariant,
  actors=EXCLUDED.actors,steps=EXCLUDED.steps,preconditions=EXCLUDED.preconditions,
  basis_fact_ids=EXCLUDED.basis_fact_ids,state=EXCLUDED.state,review=EXCLUDED.review,updated_at=now()
RETURNING id,task_id,scenario_key,title,hypothesis,invariant,actors,steps,preconditions,basis_fact_ids,state,review,created_at,updated_at`,
		id, orgID, taskID, input.ScenarioKey, input.Title, input.Hypothesis, input.Invariant,
		actors, steps, preconditions, basis, state, review).
		Scan(&item.ID, &item.TaskID, &item.ScenarioKey, &item.Title, &item.Hypothesis, &item.Invariant,
			&item.Actors, &item.Steps, &item.Preconditions, &item.BasisFactIDs, &item.State, &item.Review,
			&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Scenario{}, err
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'scenario.saved',$4)`, identity.NewID(), orgID, taskID, map[string]any{
		"scenario_id": item.ID, "scenario_key": item.ScenarioKey, "state": item.State,
	}); err != nil {
		return Scenario{}, err
	}
	return item, nil
}

func (s Store) ListByTask(ctx context.Context, orgID, taskID string) ([]Scenario, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,task_id,scenario_key,title,hypothesis,invariant,actors,steps,preconditions,basis_fact_ids,state,review,created_at,updated_at
FROM business_scenarios WHERE task_id=$1 AND organization_id=$2 ORDER BY updated_at DESC LIMIT 200`, taskID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Scenario{}
	for rows.Next() {
		var item Scenario
		if err := rows.Scan(&item.ID, &item.TaskID, &item.ScenarioKey, &item.Title, &item.Hypothesis, &item.Invariant,
			&item.Actors, &item.Steps, &item.Preconditions, &item.BasisFactIDs, &item.State, &item.Review,
			&item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
