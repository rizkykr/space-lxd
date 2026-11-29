package bench

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

const networkProvider = "https://speed.cloudflare.com"

func benchNetwork() (NetworkMeasurement, NetworkMeasurement) {
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	download := measureNetwork(client, http.MethodGet, networkProvider+"/__down?bytes=8000000", 8_000_000)
	upload := measureNetwork(client, http.MethodPost, networkProvider+"/__up", 4_000_000)
	return download, upload
}

func measureNetwork(client *http.Client, method, endpoint string, size int64) NetworkMeasurement {
	var body io.Reader
	if method == http.MethodPost {
		body = bytes.NewReader(make([]byte, size))
	}
	request, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return NetworkMeasurement{Error: "request"}
	}
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("Cache-Control", "no-cache")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/octet-stream")
	}

	var wroteUpload atomic.Bool
	if method == http.MethodPost {
		request = request.WithContext(httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{
			WroteRequest: func(info httptrace.WroteRequestInfo) { wroteUpload.Store(info.Err == nil) },
		}))
	}

	start := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return NetworkMeasurement{Error: networkError(err)}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return NetworkMeasurement{Error: fmt.Sprintf("http_%d", response.StatusCode)}
	}

	if method == http.MethodGet {
		n, err := io.Copy(io.Discard, io.LimitReader(response.Body, size+1))
		if n != size || err != nil {
			if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
				return NetworkMeasurement{Error: networkError(err)}
			}
			return NetworkMeasurement{Error: "incomplete"}
		}
	}

	if method == http.MethodPost && !wroteUpload.Load() {
		return NetworkMeasurement{Error: "incomplete"}
	}

	elapsed := time.Since(start).Seconds()
	return NetworkMeasurement{Mbps: float64(size) * 8 / elapsed / 1_000_000}
}

func networkError(err error) string {
	var dns *net.DNSError
	var network net.Error
	if errors.As(err, &dns) {
		return "dns"
	}
	if errors.As(err, &network) && network.Timeout() {
		return "timeout"
	}
	return "connection"
}
