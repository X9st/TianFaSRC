package tool

import (
	"context"
	"encoding/json"
	"time"

	"github.com/X9st/TianFaSRC/internal/enrich"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Four concurrent enrichment probes are enough to keep asset.upsert snappy on
// a busy graph without turning the app into a scanner.
var enrichSlots = make(chan struct{}, 4)

func (d Dispatcher) enrichAsset(call Call, asset task.Asset) {
	if !d.Enrich {
		return
	}
	select {
	case enrichSlots <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-enrichSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		detail, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
		if err != nil {
			return
		}
		attributes := (enrich.Enricher{Enforcer: d.Enforcer, Timeout: 6 * time.Second}).Enrich(ctx, asset.DisplayValue, detail.Scope, detail.Task.ScopeVersion)
		payload, err := json.Marshal(map[string]any{"enrichment": attributes})
		if err != nil {
			return
		}
		tag, err := d.Pool.Exec(ctx, `UPDATE assets SET attributes_json=attributes_json||$2::jsonb,last_seen_at=now() WHERE id=$1 AND organization_id=$3`, asset.ID, payload, call.OrganizationID)
		if err != nil || tag.RowsAffected() != 1 {
			return
		}
		_, _ = d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'asset.enriched',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, payload)
	}()
}
