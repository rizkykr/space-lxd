package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

type managedUpdateStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

func readManagedUpdateStatus(path string) managedUpdateStatus {
	data, err := os.ReadFile(path)
	if err == nil {
		fields := strings.Fields(string(data))
		if len(fields) == 2 {
			switch fields[1] {
			case "running", "succeeded", "failed":
				return managedUpdateStatus{ID: fields[0], State: fields[1]}
			}
		}
	}
	return managedUpdateStatus{State: "idle"}
}

func (s *Server) handleManagedSystemUpdate(w http.ResponseWriter, r *http.Request) {
	const unit = "space-lxd-update.service"
	if !fileExists("/etc/systemd/system/" + unit) {
		http.Error(w, "Dashboard updates have not been enabled. Run the installer with --enable-dashboard-updates or update with sudo space-lxd update -y.", http.StatusServiceUnavailable)
		return
	}

	status := readManagedUpdateStatus("/var/lib/space-lxd-update/status")
	switch r.Method {
	case http.MethodGet:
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
