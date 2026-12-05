package agent

import (
	"context"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
)

func TestCoverageGapsReturnOnlyUnprobedEndpoints(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	insert := func(rawPath, rawURL string, status int) {
		t.Helper()
		_, err := s.Engine.Pool.Exec(ctx, `INSERT INTO traffic(id,organization_id,task_id,method,url,host,path,status_code,remote_ip,requested_at,responded_at) VALUES($1,$2,$3,'GET',$4,'lab-unknown',$5,$6,'127.0.0.1',now(),now())`, identity.NewID(), orgID, taskID, rawURL, rawPath, status)
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("/gateway/parcels/1001", "http://lab-unknown:3000/gateway/parcels/1001", 200)
	insert("/gateway/parcels/1002", "http://lab-unknown:3000/gateway/parcels/1002", 200)
	insert("/gateway/parcels/9999", "http://lab-unknown:3000/gateway/parcels/9999", 404)
	insert("/gateway/parcels/search", "http://lab-unknown:3000/gateway/parcels/search?ref=NF-2026-1001", 200)
	for index := 0; index < 4; index++ {
		insert("/hub/overview", "http://lab-unknown:3000/hub/overview", 200)
	}
	insert("/static/app.js", "http://lab-unknown:3000/static/app.js", 200)

	gaps, err := coverageGaps(ctx, s.Engine.Pool, orgID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 1 {
		t.Fatalf("gaps=%+v", gaps)
	}
	gap := gaps[0]
	if gap.Path != "/gateway/parcels/search" || len(gap.Parameters) != 1 || gap.Parameters[0] != "ref" {
		t.Fatalf("unexpected gap %+v", gap)
	}
	if gap.Requests != 1 || gap.Host != "lab-unknown" {
		t.Fatalf("unexpected gap counters %+v", gap)
	}
}
