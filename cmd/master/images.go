package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"time"

	"lxd-manager-dashboard/pkg/lxd"
)

type imageChoice struct {
	Alias string `json:"alias"`
	Type  string `json:"type"`
}

type imageCatalogResponse struct {
	Images             []imageChoice `json:"images"`
	UnavailableRemotes []string      `json:"unavailable_remotes"`
}

func parseImageChoices(remote string, data []byte) ([]imageChoice, error) {
	var images []struct {
		Type    string `json:"type"`
		Aliases []struct {
			Name string `json:"name"`
		} `json:"aliases"`
	}
	if err := json.Unmarshal(data, &images); err != nil {
		return nil, err
	}
	seen := make(map[imageChoice]bool)
	var choices []imageChoice
	for _, image := range images {
		if image.Type != "container" && image.Type != "virtual-machine" {
			continue
		}
		for _, alias := range image.Aliases {
			if alias.Name == "" || strings.HasPrefix(alias.Name, "-") {
				continue
			}
			choice := imageChoice{Alias: remote + ":" + alias.Name, Type: image.Type}
			if !seen[choice] {
				choices = append(choices, choice)
				seen[choice] = true
			}
		}
	}
	return choices, nil
}

func (s *Server) handleImageCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.imageCatalogMu.Lock()
	defer s.imageCatalogMu.Unlock()

	if time.Since(s.imageCatalogAt) >= 5*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		remotes := []string{"ubuntu", "images"}
		type result struct {
			remote  string
			choices []imageChoice
			err     error
		}
		results := make(chan result, len(remotes))
		lxcBin := lxd.FindLXCBin()
		for _, remote := range remotes {
			go func() {
				out, err := exec.CommandContext(ctx, lxcBin, "image", "list", remote+":", "--format", "json").Output()
				if err != nil {
					results <- result{remote: remote, err: err}
					return
				}
				choices, err := parseImageChoices(remote, out)
				results <- result{remote: remote, choices: choices, err: err}
			}()
		}
		catalog := imageCatalogResponse{Images: []imageChoice{}, UnavailableRemotes: []string{}}
		for range remotes {
			result := <-results
			if result.err != nil {
				catalog.UnavailableRemotes = append(catalog.UnavailableRemotes, result.remote)
				continue
			}
			catalog.Images = append(catalog.Images, result.choices...)
		}
		slices.Sort(catalog.UnavailableRemotes)
		s.imageCatalog = catalog
		s.imageCatalogAt = time.Now()
		if len(catalog.UnavailableRemotes) > 0 {
			s.imageCatalogAt = s.imageCatalogAt.Add(-4 * time.Minute)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.imageCatalog)
}
