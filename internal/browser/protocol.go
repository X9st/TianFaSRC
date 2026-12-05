package browser

import "time"

type Action struct {
	Type     string `json:"type"`
	Selector string `json:"selector,omitempty"`
	Value    string `json:"value,omitempty"`
}

type Request struct {
	TaskID        string   `json:"task_id"`
	AuthProfileID string   `json:"auth_profile_id,omitempty"`
	URL           string   `json:"url"`
	ProxyToken    string   `json:"proxy_token"`
	Actions       []Action `json:"actions"`
}

type NetworkEvent struct {
	RequestID string `json:"request_id"`
	URL       string `json:"url"`
	Method    string `json:"method,omitempty"`
	Status    int64  `json:"status,omitempty"`
}

type Response struct {
	URL        string         `json:"url,omitempty"`
	Title      string         `json:"title,omitempty"`
	HTML       string         `json:"html,omitempty"`
	Events     []NetworkEvent `json:"events,omitempty"`
	Screenshot []byte         `json:"screenshot,omitempty"`
	CapturedAt time.Time      `json:"captured_at,omitempty"`
	Error      string         `json:"error,omitempty"`
}
