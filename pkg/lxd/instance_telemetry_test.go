package lxd

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type telemetryTransport func(*http.Request) (*http.Response, error)

func (fn telemetryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestListInstanceTelemetry(t *testing.T) {
	client := &Client{
		SocketPath: t.TempDir(),
		httpClient: &http.Client{Transport: telemetryTransport(func(r *http.Request) (*http.Response, error) {
			body := "{}"
			if r.URL.Path == "/1.0/instances" {
				body = `{"metadata":[
					{"name":"running","status":"Running","last_used_at":"2025-01-15T09:30:00+07:00","state":{"pid":42,"cpu":{"usage":2400000000},"network":{
						"eth0":{"counters":{"bytes_received":2000,"bytes_sent":0}},
						"eth1":{"counters":{"bytes_received":3000,"bytes_sent":1000}},
						"lo":{"counters":{"bytes_received":100,"bytes_sent":100}},
						"loop":{"type":"loopback","counters":{"bytes_received":200,"bytes_sent":200}}}}},
					{"name":"unavailable","last_used_at":"invalid","state":{"cpu":{"usage":-1}}},
					{"name":"stopped","last_used_at":"0001-01-01T00:00:00Z"}
				]}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	instances, err := client.ListInstances()
	if err != nil || len(instances) != 3 {
		t.Fatalf("ListInstances: %v, %v", instances, err)
	}
	if instances[0].LastStartedAt != "2025-01-15T02:30:00Z" || instances[1].LastStartedAt != "" || instances[2].LastStartedAt != "" {
		t.Fatal("expected only valid last-start timestamps")
	}
	got := instances[0].Telemetry
	if got == nil || got.SampledAtMS <= 0 || got.PID != 42 || got.CPUUsageNS == nil || *got.CPUUsageNS != 2400000000 ||
		got.RXBytes == nil || *got.RXBytes != 5000 || got.TXBytes == nil || *got.TXBytes != 1000 {
		t.Fatalf("unexpected telemetry: %+v", got)
	}
	if instances[1].Telemetry.CPUUsageNS != nil || instances[1].Telemetry.RXBytes != nil || instances[2].Telemetry != nil {
		t.Fatal("unsupported counters must stay unavailable")
	}
}
