package tool

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/task"
)

type coverageInput struct{}
type coverageRow struct {
	id, method, url  string
	status           int
	identity         string
	findingID        string
	requestHash      string
	requestBodyBytes int64
	parameters       []coverageParameter
}
type coverageParameter struct{ location, name, value string }
type coverageIdentity struct{ id, origin string }
type coverageCell struct {
	Origin          string   `json:"origin"`
	Host            string   `json:"host"`
	Path            string   `json:"path"`
	Method          string   `json:"method"`
	Parameter       string   `json:"parameter"`
	Location        string   `json:"location"`
	AuthProfileID   string   `json:"auth_profile_id"`
	State           string   `json:"state"`
	Requests        int      `json:"requests"`
	ValueVariants   int      `json:"value_variants"`
	FindingIDs      []string `json:"finding_ids"`
	SampleTrafficID string   `json:"sample_traffic_id,omitempty"`
}
type endpointCoverage struct {
	Origin          string   `json:"origin"`
	Host            string   `json:"host"`
	Path            string   `json:"path"`
	Method          string   `json:"method"`
	Requests        int      `json:"requests"`
	StatusCodes     []int    `json:"status_codes"`
	QueryParameters []string `json:"query_parameters"`
	AuthProfileIDs  []string `json:"auth_profile_ids"`
}
type coverageReport struct {
	EntriesScanned int                `json:"entries_scanned"`
	Truncated      bool               `json:"truncated"`
	Endpoints      []endpointCoverage `json:"endpoints"`
	Cells          []coverageCell     `json:"cells"`
}

func validateCoverage(raw json.RawMessage) error {
	var input coverageInput
	if err := decodeStrict(raw, &input); err != nil {
		return task.ErrInvalid
	}
	return nil
}

// Only parameter names and in-memory value fingerprints leave this parser.
// Raw body values, credentials and filenames never enter the coverage output.
func requestParameters(raw []byte) []coverageParameter {
	request, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(raw)))
	if err != nil {
		return nil
	}
	defer request.Body.Close()
	if request.ContentLength > 64<<10 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(request.Body, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		return nil
	}
	contentType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil {
		return nil
	}
	result := []coverageParameter{}
	add := func(location, name, value string) {
		if name != "" && len(name) <= 120 && len(result) < 50 {
			result = append(result, coverageParameter{location, name, value})
		}
	}
	switch contentType {
	case "application/x-www-form-urlencoded":
		values, err := url.ParseQuery(string(data))
		if err != nil {
			return nil
		}
		for name, variants := range values {
			for _, value := range variants {
				add("form", name, value)
			}
		}
	case "application/json":
		var values map[string]json.RawMessage
		if json.Unmarshal(data, &values) != nil {
			return nil
		}
		for name, value := range values {
			add("json", name, string(value))
		}
	case "multipart/form-data":
		reader := multipart.NewReader(bytes.NewReader(data), params["boundary"])
		for len(result) < 50 {
			part, err := reader.NextPart()
			if err != nil {
				break
			}
			add("multipart", part.FormName(), "present")
			part.Close()
		}
	}
	return result
}

func summarizeCoverage(rows []coverageRow) coverageReport {
	return summarizeCoverageWithIdentities(rows, nil)
}

func summarizeCoverageWithIdentities(rows []coverageRow, identities []coverageIdentity) coverageReport {
	report := coverageReport{Endpoints: []endpointCoverage{}, Cells: []coverageCell{}}
	if len(rows) > 1000 {
		report.Truncated = true
		rows = rows[:1000]
	}
	report.EntriesScanned = len(rows)
	type accumulator struct {
		endpointCoverage
		statuses   map[int]bool
		params     map[string]bool
		identities map[string]bool
	}
	items := map[string]*accumulator{}
	type cellAccumulator struct {
		coverageCell
		variants map[string]bool
		findings map[string]bool
	}
	cells := map[string]*cellAccumulator{}
	endpointParams := map[string]map[string]bool{}
	endpointOrigin := map[string]string{}
	endpointHost := map[string]string{}
	for _, row := range rows {
		if len(row.method) > 32 || len(row.identity) > 120 {
			report.Truncated = true
			continue
		}
		if len(row.url) > 8192 {
			report.Truncated = true
			continue
		}
		parsed, err := url.Parse(row.url)
		if err != nil || parsed.Hostname() == "" {
			continue
		}
		host := strings.ToLower(parsed.Hostname())
		path := parsed.EscapedPath()
		if path == "" {
			path = "/"
		}
		if len(host) > 253 || len(path) > 512 {
			report.Truncated = true
			continue
		}
		port := parsed.Port()
		if port == "" {
			if parsed.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			continue
		}
		origin := parsed.Scheme + "://" + net.JoinHostPort(host, port)
		key := origin + "\x00" + path + "\x00" + row.method
		endpointOrigin[key], endpointHost[key] = origin, host
		item := items[key]
		if item == nil {
			item = &accumulator{endpointCoverage: endpointCoverage{Origin: origin, Host: host, Path: path, Method: row.method, StatusCodes: []int{}, QueryParameters: []string{}, AuthProfileIDs: []string{}}, statuses: map[int]bool{}, params: map[string]bool{}, identities: map[string]bool{}}
			items[key] = item
		}
		item.Requests++
		if row.status >= 100 && row.status <= 599 {
			item.statuses[row.status] = true
		}
		parameters := append([]coverageParameter{}, row.parameters...)
		for name, values := range parsed.Query() {
			for _, value := range values {
				parameters = append(parameters, coverageParameter{"query", name, value})
			}
		}
		if len(parameters) == 0 {
			parameters = []coverageParameter{{"none", "", ""}}
		}
		seenCells := map[string]bool{}
		for _, parameter := range parameters {
			name := parameter.name
			if name != "" && len(name) > 120 {
				report.Truncated = true
				continue
			}
			if endpointParams[key] == nil {
				endpointParams[key] = map[string]bool{}
			}
			endpointParams[key][parameter.location+"\x00"+name] = true
			cellKey := key + "\x00" + parameter.location + "\x00" + name + "\x00" + row.identity
			cell := cells[cellKey]
			if cell == nil {
				cell = &cellAccumulator{coverageCell: coverageCell{Origin: origin, Host: host, Path: path, Method: row.method, Location: parameter.location, Parameter: name, AuthProfileID: row.identity, State: "observed", FindingIDs: []string{}, SampleTrafficID: row.id}, variants: map[string]bool{}, findings: map[string]bool{}}
				cells[cellKey] = cell
			}
			if !seenCells[cellKey] {
				cell.Requests++
				seenCells[cellKey] = true
			}
			digest := sha256.Sum256([]byte(parameter.value))
			cell.variants[hex.EncodeToString(digest[:])] = true
			if row.findingID != "" {
				cell.State = "evidenced"
				cell.findings[row.findingID] = true
			}
			if parameter.location == "query" && name != "" && (len(item.params) < 50 || item.params[name]) {
				item.params[name] = true
			} else if parameter.location == "query" && name != "" {
				report.Truncated = true
			}
		}
		if row.identity != "" {
			if len(item.identities) < 20 || item.identities[row.identity] {
				item.identities[row.identity] = true
			} else {
				report.Truncated = true
			}
		}
	}
	for key, names := range endpointParams {
		identityIDs := []string{""}
		for _, identity := range identities {
			if strings.EqualFold(identity.origin, endpointOrigin[key]) {
				identityIDs = append(identityIDs, identity.id)
			}
		}
		for name := range names {
			for _, id := range identityIDs {
				cellKey := key + "\x00" + name + "\x00" + id
				if cells[cellKey] == nil {
					parts := strings.Split(key, "\x00")
					parameter := strings.SplitN(name, "\x00", 2)
					cells[cellKey] = &cellAccumulator{coverageCell: coverageCell{Origin: parts[0], Host: endpointHost[key], Path: parts[1], Method: parts[2], Location: parameter[0], Parameter: parameter[1], AuthProfileID: id, State: "untested", FindingIDs: []string{}}, variants: map[string]bool{}, findings: map[string]bool{}}
				}
			}
		}
	}
	for _, cell := range cells {
		cell.ValueVariants = len(cell.variants)
		for id := range cell.findings {
			cell.FindingIDs = append(cell.FindingIDs, id)
		}
		sort.Strings(cell.FindingIDs)
		report.Cells = append(report.Cells, cell.coverageCell)
	}
	sort.Slice(report.Cells, func(i, j int) bool {
		a, b := report.Cells[i], report.Cells[j]
		if a.Origin != b.Origin {
			return a.Origin < b.Origin
		}
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		if a.Location != b.Location {
			return a.Location < b.Location
		}
		if a.Parameter != b.Parameter {
			return a.Parameter < b.Parameter
		}
		return a.AuthProfileID < b.AuthProfileID
	})
	if len(report.Cells) > 500 {
		report.Cells = report.Cells[:500]
		report.Truncated = true
	}
	for _, item := range items {
		for code := range item.statuses {
			item.StatusCodes = append(item.StatusCodes, code)
		}
		sort.Ints(item.StatusCodes)
		for name := range item.params {
			item.QueryParameters = append(item.QueryParameters, name)
		}
		sort.Strings(item.QueryParameters)
		for id := range item.identities {
			item.AuthProfileIDs = append(item.AuthProfileIDs, id)
		}
		sort.Strings(item.AuthProfileIDs)
		report.Endpoints = append(report.Endpoints, item.endpointCoverage)
	}
	sort.Slice(report.Endpoints, func(i, j int) bool {
		a, b := report.Endpoints[i], report.Endpoints[j]
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Method < b.Method
	})
	if len(report.Endpoints) > 100 {
		report.Endpoints = report.Endpoints[:100]
		report.Truncated = true
	}
	return report
}

func (d Dispatcher) trafficCoverage(ctx context.Context, call Call) (Result, error) {
	if err := validateCoverage(call.Input); err != nil {
		return Result{}, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT t.id::text,t.method,left(t.url,8193),t.status_code,coalesce(c.input->>'auth_profile_id',''),coalesce(f.id::text,''),coalesce(t.request_sha256,''),t.request_body_bytes FROM traffic t LEFT JOIN tool_calls c ON c.id=t.tool_call_id AND c.organization_id=t.organization_id AND c.task_id=t.task_id LEFT JOIN LATERAL (SELECT f.id FROM evidence_snapshots s JOIN evidence_bindings b ON b.snapshot_id=s.id AND b.role='proof' JOIN findings f ON f.id=b.finding_id AND f.task_id=t.task_id AND f.organization_id=t.organization_id WHERE s.source_traffic_id=t.id AND s.task_id=t.task_id AND s.organization_id=t.organization_id LIMIT 1) f ON true WHERE t.organization_id=$1 AND t.task_id=$2 ORDER BY t.requested_at DESC,t.id DESC LIMIT 1001`, call.OrganizationID, call.TaskID)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	values := []coverageRow{}
	for rows.Next() {
		var row coverageRow
		if err = rows.Scan(&row.id, &row.method, &row.url, &row.status, &row.identity, &row.findingID, &row.requestHash, &row.requestBodyBytes); err != nil {
			return Result{}, err
		}
		values = append(values, row)
	}
	if err = rows.Err(); err != nil {
		return Result{}, err
	}
	store := blob.Store{Root: d.DataDir}
	for i := range values {
		if values[i].requestHash == "" || values[i].requestBodyBytes < 1 || values[i].requestBodyBytes > 64<<10 {
			continue
		}
		raw, err := store.Read(ctx, values[i].requestHash)
		if err != nil {
			return Result{}, err
		}
		values[i].parameters = requestParameters(raw)
	}
	identityRows, err := d.Pool.Query(ctx, `SELECT id::text,origin FROM task_http_identities WHERE organization_id=$1 AND task_id=$2 ORDER BY id LIMIT 21`, call.OrganizationID, call.TaskID)
	if err != nil {
		return Result{}, err
	}
	defer identityRows.Close()
	identities := []coverageIdentity{}
	for identityRows.Next() {
		var item coverageIdentity
		if err := identityRows.Scan(&item.id, &item.origin); err != nil {
			return Result{}, err
		}
		identities = append(identities, item)
	}
	if err := identityRows.Err(); err != nil {
		return Result{}, err
	}
	identitiesTruncated := len(identities) > 20
	if identitiesTruncated {
		identities = identities[:20]
	}
	report := summarizeCoverageWithIdentities(values, identities)
	report.Truncated = report.Truncated || identitiesTruncated
	output, _ := json.Marshal(report)
	return Result{Summary: "任务流量覆盖矩阵", Output: output, ContentType: "application/json", Truncated: report.Truncated}, nil
}

func (d Dispatcher) TrafficCoverage(ctx context.Context, orgID, taskID string) (json.RawMessage, error) {
	result, err := d.trafficCoverage(ctx, Call{OrganizationID: orgID, TaskID: taskID, Input: json.RawMessage(`{}`)})
	return result.Output, err
}
