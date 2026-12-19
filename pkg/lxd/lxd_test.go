package lxd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	good := []string{"web1", "a", "Web-1", "x9-y", "n0de_master"}
	bad := []string{"", "-x", "a b", "a;b", "a$b", "a`b", "a/b", "a.b", "a\nb", "a\"b", "a'b", "a;rm -rf", "a|b", "a&&b", "a>b", stringsRepeat("a", 100)}
	for _, g := range good {
		if !validName(g) {
			t.Fatalf("should accept %q", g)
		}
	}
	for _, b := range bad {
		if validName(b) {
			t.Fatalf("should reject %q", b)
		}
	}
}

func TestNormalizeTemplatePreset(t *testing.T) {
	for preset, want := range map[string]string{"": "none", "none": "none", "docker": "docker", "nginx": "nginx", "nodejs": "nodejs", "python": "python"} {
		got, err := normalizeTemplatePreset(preset)
		if err != nil || got != want {
			t.Errorf("normalizeTemplatePreset(%q) = %q, %v; want %q", preset, got, err, want)
		}
	}
	if _, err := normalizeTemplatePreset("curl-payload"); err == nil {
		t.Fatal("unknown template preset was accepted")
	}
}

func TestTemplateReadinessCheck(t *testing.T) {
	checks := map[string][]string{
		"docker": {"command -v docker", "docker compose version", "systemctl is-active", "docker info"},
		"nginx":  {"command -v nginx", "systemctl is-active"},
		"nodejs": {"command -v node", "command -v npm", "command -v pm2"},
		"python": {"import fastapi, uvicorn"},
	}
	for preset, required := range checks {
		check := templateReadinessCheck(preset)
		for _, part := range required {
			if !strings.Contains(check, part) {
				t.Errorf("readiness check for %s missing %q: %s", preset, part, check)
			}
		}
	}
	if templateReadinessCheck("custom") != "" {
		t.Fatal("unsupported templates must not receive a readiness check")
	}
}

func TestDockerStorageSetup(t *testing.T) {
	const fallback = `{"features":{"containerd-snapshotter":false},"storage-driver":"vfs"}`
	for _, tc := range []struct {
		name     string
		mount    string
		busy     bool
		existing string
		want     string
	}{
		{name: "overlay works", mount: `cp "$probe/lower/file" "$probe/merged/file"`},
		{name: "busy mount stops cleanup", mount: "umount() { return 1; }", busy: true},
		{name: "lower layer invisible", mount: "return 0", want: fallback},
		{name: "copy-up fails", mount: `ln "$probe/lower/file" "$probe/merged/file"`, want: fallback},
		{name: "whiteout fails", mount: `cp "$probe/lower/file" "$probe/merged/file"; rm() { [ "$1" != "$probe/merged/file" ] && command rm "$@"; }`, want: fallback},
		{name: "overlay fails", mount: "return 32", want: fallback},
		{name: "preserve existing config", mount: "return 32", existing: "{}", want: "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			config := filepath.Join(root, "docker", "daemon.json")
			if tc.existing != "" {
				if err := os.MkdirAll(filepath.Dir(config), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(config, []byte(tc.existing), 0644); err != nil {
					t.Fatal(err)
				}
			}
			script := strings.NewReplacer("/etc/docker", root+"/docker", "/var/lib/containerd", root+"/containerd").Replace(dockerStorageSetup)
			script = "mount() { " + tc.mount + "; }\numount() { return 0; }\n" + script
			out, err := exec.Command("sh", "-c", script).CombinedOutput()
			if tc.busy {
				files, _ := filepath.Glob(root + "/containerd/.overlay-check.*/lower/file")
				if err == nil || len(files) != 1 {
					t.Fatalf("must abort before deleting a mounted probe: %v, %s", err, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("storage setup: %v: %s", err, out)
			}
			if leftovers, err := filepath.Glob(root + "/containerd/.overlay-check.*"); err != nil || len(leftovers) != 0 {
				t.Fatalf("probe cleanup: %v, %v", leftovers, err)
			}
			got, err := os.ReadFile(config)
			if tc.want == "" && os.IsNotExist(err) {
				return
			}
			if err != nil || strings.TrimSpace(string(got)) != tc.want {
				t.Fatalf("daemon config = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestCloudInitState(t *testing.T) {
	for output, want := range map[string]string{
		"status: done":                         "done",
		"status: running":                      "running",
		"status: not run":                      "not run",
		"status: error":                        "error",
		"unexpected":                           "unknown",
		"extended_status: done\nstatus: error": "error",
		"status: done-with-errors":             "unknown",
		"STATUS:   Running\r\n":                "running",
	} {
		if got := cloudInitState(output); got != want {
			t.Errorf("cloudInitState(%q) = %q, want %q", output, got, want)
		}
	}
}

func stringsRepeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestParseSSHKey(t *testing.T) {
	// a valid ed25519 key line
	valid := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB3s8Y3eC4Nm8mZ5Jq1xJ5K4v1k3p0l2n4o5p6q7r8s9 comment-here"
	out, err := ParseSSHKey(valid)
	if err != nil {
		t.Fatal("valid key rejected", err)
	}
	if out == "" || containsAny(out, []string{"\n", "\r", "#"}) {
		t.Fatalf("not normalized: %q", out)
	}
	// injection attempts rejected
	bad := []string{
		"",
		"ssh-ed25519 AAAA\nruncmd:\n - evil",
		"ssh-ed25519 AAAA x'; rm -rf /; #",
		"not a key",
		"ssh-rsa", // incomplete
	}
	for _, b := range bad {
		if _, err := ParseSSHKey(b); err == nil {
			t.Fatalf("should reject %q", b)
		}
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}

func TestParseMemMB(t *testing.T) {
	cases := map[string]int64{
		"":        0,
		"2GB":     2048,
		"2GiB":    2048,
		"2048MB":  2048,
		"2048MiB": 2048,
		"1GiB":    1024,
		"50%":     0,
		"foo":     0,
	}
	for in, want := range cases {
		if got := parseMemMB(in); got != want {
			t.Fatalf("parseMemMB(%q)=%d want %d", in, got, want)
		}
	}
}

func TestSafeZoneName(t *testing.T) {
	if !safeZoneName("Asia/Jakarta") {
		t.Fatal("valid tz")
	}
	if !safeZoneName("UTC") {
		t.Fatal("UTC")
	}
	bad := []string{"", "a'b", `a"b`, "a;b", "a b", "..", "a/../b", "a$b", "a\nb", `a\b`, "a&b", "a|b"}
	for _, b := range bad {
		if safeZoneName(b) {
			t.Fatalf("should reject %q", b)
		}
	}
}

func TestRecordedImageNameUsesInstalledLTSVersion(t *testing.T) {
	config := map[string]string{
		"user.space_lxd.image": "ubuntu:lts",
		"image.version":        "26.04",
		"image.release":        "resolute",
		"image.os":             "Ubuntu",
		"image.description":    "Ubuntu 26.04 LTS amd64",
	}
	if got := recordedImageName(config); got != "Ubuntu 26.04 LTS" {
		t.Fatalf("recorded image = %q", got)
	}
	delete(config, "image.version")
	if got := recordedImageName(config); got != "Ubuntu 26.04 LTS amd64" {
		t.Fatalf("recorded image without version property = %q", got)
	}
	config["user.space_lxd.image"] = "ubuntu:24.04"
	if got := recordedImageName(config); got != "ubuntu:24.04" {
		t.Fatalf("explicit image = %q", got)
	}
}

func TestInstanceLaunchConfigByType(t *testing.T) {
	opts := LaunchOptions{Nesting: true, CPUAllowance: "75"}
	args := instanceLaunchConfig(opts, "Etc/UTC")
	for _, value := range []string{"security.privileged=false", "security.nesting=true", "limits.cpu.allowance=75%", "limits.memory.swap=false"} {
		if !slices.Contains(args, value) {
			t.Errorf("container launch missing %q: %v", value, args)
		}
	}
	opts.Privileged = true
	if !slices.Contains(instanceLaunchConfig(opts, "Etc/UTC"), "security.privileged=true") {
		t.Error("explicit privileged container setting was lost")
	}
	opts.Type = "virtual-machine"
	if got := instanceLaunchConfig(opts, "Etc/UTC"); !slices.Equal(got, []string{"--vm"}) {
		t.Errorf("VM received container-only settings: %v", got)
	}
}

func TestExplainLaunchFailure(t *testing.T) {
	const raw = "Failed initialising instance: LXD doesn't have a uid/gid allocation. In this mode, only privileged containers are supported"
	explained := ExplainLaunchFailure(raw)
	if !strings.HasPrefix(explained, raw) || !strings.Contains(explained, "/proc/1/uid_map") ||
		ExplainLaunchFailure(explained) != explained {
		t.Fatalf("unexpected launch diagnosis: %q", explained)
	}
	const other = "Failed to pull image"
	if ExplainLaunchFailure(other) != other {
		t.Fatal("unrelated launch failure was changed")
	}
}
