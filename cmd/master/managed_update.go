package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type managedUpdateStatus struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Result string `json:"result,omitempty"`
	Log    string `json:"log,omitempty"`
}

func readManagedUpdateStatus(path string) managedUpdateStatus {
	data, err := os.ReadFile(path)
	if err == nil {
		fields := strings.Fields(string(data))
		if len(fields) == 2 || len(fields) == 3 {
			switch fields[1] {
			case "running", "succeeded", "failed":
				status := managedUpdateStatus{ID: fields[0], State: fields[1]}
				if len(fields) == 3 {
					status.Result = fields[2]
				}
				return status
			}
		}
	}
	return managedUpdateStatus{State: "idle"}
}

func readManagedUpdateLog(directory, id string) string {
	const maxLogBytes = 24 << 10
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		return ""
	}
	log, err := os.Open(filepath.Join(directory, id+".log"))
	if err != nil {
		return ""
	}
	defer log.Close()

	info, err := log.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	offset := max(info.Size()-maxLogBytes, 0)
	if _, err := log.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(log, maxLogBytes))
	output := string(data)
	if offset > 0 {
		_, output, _ = strings.Cut(output, "\n")
	}
	return strings.TrimSpace(output)
}

const managedUpdateUnit = "space-lxd-update.service"

func managedDashboardUpdatesEnabled() bool {
	return fileExists("/etc/systemd/system/" + managedUpdateUnit)
}

func (s *Server) handleManagedSystemUpdate(w http.ResponseWriter, r *http.Request) {
	const unit = managedUpdateUnit
	if !managedDashboardUpdatesEnabled() {
		http.Error(w, "Dashboard updates have not been enabled. Run the installer with --enable-dashboard-updates or update with sudo space-lxd update -y.", http.StatusServiceUnavailable)
		return
	}

	const directory = "/var/lib/space-lxd-update"
	status := readManagedUpdateStatus(filepath.Join(directory, "status"))
	switch r.Method {
	case http.MethodGet:
		status.Log = readManagedUpdateLog(directory, status.ID)
		w.Header().Set("Cache-Control", "no-store")
	case http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if status.State == "running" {
			output, _ := exec.CommandContext(ctx, "/usr/bin/systemctl", "is-active", unit).Output()
			switch strings.TrimSpace(string(output)) {
			case "activating", "active", "deactivating":
				http.Error(w, "An update is already running.", http.StatusConflict)
				return
			}
		}
		if err := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "/usr/bin/systemctl", "start", "--no-block", unit).Run(); err != nil {
			http.Error(w, "Could not start the update service. On the host, check: journalctl -u "+unit, http.StatusServiceUnavailable)
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusAccepted)
	}
	_ = json.NewEncoder(w).Encode(status)
}
