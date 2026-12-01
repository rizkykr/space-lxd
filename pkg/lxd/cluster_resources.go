package lxd

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

var (
	errNoMetadata       = errors.New("lxd api response carried no metadata")
	errUnsafeAPIPath    = errors.New("lxd api path must start with /1.0/")
	errAPIRequestFailed = errors.New("lxd api request failed")
)

// Storage pools and networks are read through the LXD REST API rather than by
// parsing `lxc` CSV output: the dashboard asks for them on demand (wizard,
// compatibility probe), CSV column positions are brittle when descriptions
// contain commas, and the previous fallbacks invented values ("Used: Active",
// "Managed: true") that callers could not trust. CSV parsing remains the
// fallback for hosts whose socket is unreachable.

type spaceAPI struct {
	Total json.Number `json:"total"`
	Used  json.Number `json:"used"`
}

type storagePoolAPIEntry struct {
	Name   string    `json:"name"`
	Driver string    `json:"driver"`
	Status string    `json:"status"`
	UsedBy []string  `json:"used_by"`
	Space  *spaceAPI `json:"space"`
}

type networkAPIEntry struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Managed bool              `json:"managed"`
	Status  string            `json:"status"`
	Config  map[string]string `json:"config"`
}

func decodeAPIList(body []byte, target any) error {
	var envelope struct {
		StatusCode int             `json:"status_code"`
		Metadata   json.RawMessage `json:"metadata"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	if len(envelope.Metadata) == 0 {
		return errNoMetadata
	}
	return json.Unmarshal(envelope.Metadata, target)
}

func parseGB(value json.Number) float64 {
	bytes, err := value.Int64()
	if err != nil {
		return 0
	}
	return float64(bytes) / (1 << 30)
}

func parseStoragePoolsJSON(data []byte) ([]StoragePool, error) {
	var entries []storagePoolAPIEntry
	if err := decodeAPIList(data, &entries); err != nil {
		return nil, err
	}
	pools := []StoragePool{}
	for _, entry := range entries {
		if entry.Name == "" {
			continue
		}
		pool := StoragePool{
			Name:   entry.Name,
			Driver: entry.Driver,
			Status: entry.Status,
			UsedBy: len(entry.UsedBy),
		}
		if entry.Space != nil {
			pool.SpaceTotalGB = parseGB(entry.Space.Total)
			pool.SpaceUsedGB = parseGB(entry.Space.Used)
		}
		pools = append(pools, pool)
	}
	return pools, nil
}

func parseNetworksJSON(data []byte) ([]LXDNetwork, error) {
	var entries []networkAPIEntry
	if err := decodeAPIList(data, &entries); err != nil {
		return nil, err
	}
	nets := []LXDNetwork{}
	for _, entry := range entries {
		if entry.Name == "" {
			continue
		}
		ipv4 := "-"
		if address := entry.Config["ipv4.address"]; address != "" {
			ipv4 = address
		}
		nets = append(nets, LXDNetwork{
			Name:    entry.Name,
			Type:    entry.Type,
			IPv4:    ipv4,
			Managed: entry.Managed,
		})
	}
	return nets, nil
}

func (c *Client) listStoragePoolsREST() ([]StoragePool, error) {
	body, err := c.getAPI("/1.0/storage-pools?recursion=1")
	if err != nil {
		return nil, err
	}
	return parseStoragePoolsJSON(body)
}

func (c *Client) listNetworksREST() ([]LXDNetwork, error) {
	body, err := c.getAPI("/1.0/networks?recursion=1")
	if err != nil {
		return nil, err
	}
	return parseNetworksJSON(body)
}

// getAPI fetches a LXD REST endpoint over the local unix socket.
func (c *Client) getAPI(path string) ([]byte, error) {
	if path == "" || !strings.HasPrefix(path, "/1.0/") {
		return nil, errUnsafeAPIPath
	}
	resp, err := c.httpClient.Get("http://unix" + path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errAPIRequestFailed
	}
	return io.ReadAll(resp.Body)
}
