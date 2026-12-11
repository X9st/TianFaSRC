package browser

import "time"

type Action struct {
	Type string `json:"type"`
	// Selector drives the page through the CDP driver; Ref drives it through
	// Playwright's accessibility snapshot. Both stay supported so a worker can
	// keep old scripts while new ones use refs.
	Selector string `json:"selector,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Value    string `json:"value,omitempty"`
	// Exec carries a raw Playwright CLI verb (Type=="exec"). Args are passed
	// through after the white-list check; the fixed verbs above stay for the
	// calls worth naming in the tool surface.
	Exec string   `json:"exec,omitempty"`
	Args []string `json:"args,omitempty"`
}

type Request struct {
	TaskID        string   `json:"task_id"`
	AuthProfileID string   `json:"auth_profile_id,omitempty"`
	URL           string   `json:"url"`
	ProxyToken    string   `json:"proxy_token"`
	Actions       []Action `json:"actions"`
	// Seed carries the stored identity into the browser, so a task that names an
	// auth profile starts already logged in instead of having to log in again.
	Seed *Seed `json:"seed,omitempty"`
}

// Seed is the stored identity applied to a fresh page: cookies become browser
// cookies, other headers are replayed on every request from that page.
type Seed struct {
	Cookies []Cookie          `json:"cookies,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type NetworkEvent struct {
	RequestID string `json:"request_id"`
	URL       string `json:"url"`
	Method    string `json:"method,omitempty"`
	Status    int64  `json:"status,omitempty"`
}

// SnapshotItem is one interactive node from the accessibility tree. It replaces
// the full OuterHTML dump: same information, two orders of magnitude smaller.
type SnapshotItem struct {
	Ref  string `json:"ref"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

type Response struct {
	URL      string         `json:"url,omitempty"`
	Title    string         `json:"title,omitempty"`
	HTML     string         `json:"html,omitempty"`
	Snapshot string         `json:"snapshot,omitempty"`
	Items    []SnapshotItem `json:"items,omitempty"`
	// Output is the text a read-only CLI verb printed (cookie-list, eval, …).
	Output string `json:"output,omitempty"`
	// Blocked names the human-only challenge on the page (captcha, slider, SMS
	// code). A worker cannot pass it, so the run is parked for the operator
	// instead of being retried until the direction burns its budget.
	Blocked    string         `json:"blocked,omitempty"`
	Events     []NetworkEvent `json:"events,omitempty"`
	Screenshot []byte         `json:"screenshot,omitempty"`
	CapturedAt time.Time      `json:"captured_at,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// --- operator takeover ---
//
// Takeover drives the same page a worker is using, so the protocol reuses the
// task+auth-profile session key. Frames are a view, not evidence: they are never
// persisted, and only the operator's role check stands between them and the
// login page they may show.

type FrameRequest struct {
	TaskID        string `json:"task_id"`
	AuthProfileID string `json:"auth_profile_id,omitempty"`
}

type Frame struct {
	Image     []byte    `json:"image,omitempty"`
	Width     int       `json:"width,omitempty"`
	Height    int       `json:"height,omitempty"`
	URL       string    `json:"url,omitempty"`
	Title     string    `json:"title,omitempty"`
	TakenOver bool      `json:"taken_over,omitempty"`
	At        time.Time `json:"at,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// InputEvent is a viewport-space user action. Coordinates are CSS pixels in the
// frame's own coordinate system, so the UI never has to know device scale.
type InputEvent struct {
	Type   string  `json:"type"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Text   string  `json:"text,omitempty"`
	Key    string  `json:"key,omitempty"`
	DeltaY float64 `json:"delta_y,omitempty"`
}

type InputRequest struct {
	TaskID        string       `json:"task_id"`
	AuthProfileID string       `json:"auth_profile_id,omitempty"`
	Events        []InputEvent `json:"events"`
}

type TakeoverRequest struct {
	TaskID        string `json:"task_id"`
	AuthProfileID string `json:"auth_profile_id,omitempty"`
	ProxyToken    string `json:"proxy_token"`
	Seconds       int    `json:"seconds,omitempty"`
}

type TakeoverState struct {
	OK        bool   `json:"ok"`
	TakenOver bool   `json:"taken_over,omitempty"`
	ReleaseAt string `json:"release_at,omitempty"`
	URL       string `json:"url,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Cookie is one browser cookie as the CLI reports it.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	HTTPOnly bool   `json:"http_only,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
}

// SessionState is what the page knows about the identity it is logged in as.
type SessionState struct {
	URL        string            `json:"url,omitempty"`
	Origin     string            `json:"origin,omitempty"`
	Cookies    []Cookie          `json:"cookies,omitempty"`
	LocalStore map[string]string `json:"local_storage,omitempty"`
	Error      string            `json:"error,omitempty"`
}
