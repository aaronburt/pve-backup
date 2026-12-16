package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func exampleConfig(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "..", "..", "examples", "pve-backup.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func replaceOnce(t *testing.T, text, old, replacement string) string {
	t.Helper()
	if strings.Count(text, old) != 1 {
		t.Fatalf("expected exactly one %q in example config", old)
	}
	return strings.Replace(text, old, replacement, 1)
}

func TestExampleConfigIsValid(t *testing.T) {
	cfg, err := Parse([]byte(exampleConfig(t)))
	if err != nil {
		t.Fatalf("example config rejected: %v", err)
	}
	if got := fmt.Sprint(cfg.Guests.ExcludedVMs, cfg.Guests.OptionalVMs, cfg.Guests.SundayVMs); got != "[114 118] [117] [203]" {
		t.Errorf("guest lists = %s", got)
	}
	if cfg.Schedule.GuardHours != 20 || cfg.Retention.KeepDaily != 7 || cfg.Borg.ChunkerParams != "15,23,17,4095" {
		t.Errorf("unexpected values: %+v", cfg)
	}
	if cfg.Notifications.WebhookPolicy != WebhookWarn || cfg.Notifications.WebhookURL.Reveal() != "https://hooks.example.invalid/pve-backup" {
		t.Errorf("notifications = %+v", cfg.Notifications)
	}
	if got := ReplacedPathWithinRemote(cfg.Offsite); got != "_replaced" {
		t.Errorf("replaced path within remote = %q", got)
	}
}

func TestOptionalSectionsAndDisabledSnapshot(t *testing.T) {
	text := exampleConfig(t)
	text = text[:strings.Index(text, "notifications:")]
	text = replace("enabled: true", "enabled: false")(text)
	text = replaceRegion("  paths:\n    - /etc/pve\n", "borg:", "  paths: []\n\n")(text)
	cfg, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("valid variant rejected: %v", err)
	}
	if cfg.Notifications != nil || cfg.HostSnapshot.Enabled || len(cfg.HostSnapshot.Paths) != 0 {
		t.Fatalf("unexpected optional values: %+v", cfg)
	}
}

func TestWebhookURLIsOptionalWithinNotifications(t *testing.T) {
	text := replaceOnce(t, exampleConfig(t), "  webhook_url: \"https://hooks.example.invalid/pve-backup\"\n", "")
	cfg, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("rejected: %v", err)
	}
	if cfg.Notifications.WebhookURL.IsSet() {
		t.Fatal("webhook URL should be unset")
	}
}

func TestInvalidConfigs(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(string) string
		wantPath string
		wantText string
	}{
		{"unknown top-level key", appendText("extra: 1\n"), "extra", "unknown key"},
		{"typo suggests the right key", replace("  keep_daily: 7", "  keep_daly: 7"), "retention.keep_daly", `did you mean "keep_daily"`},
		{"typo also reports missing key", replace("  keep_daily: 7", "  keep_daly: 7"), "retention.keep_daily", "missing required key"},
		{"duplicate key", replace("  keep_daily: 7\n", "  keep_daily: 7\n  keep_daily: 9\n"), "retention.keep_daily", "duplicate key"},
		{"missing section", replace("schedule:\n  guard_hours: 20\n", ""), "schedule", "missing required key"},
		{"empty section", replace("schedule:\n  guard_hours: 20\n", "schedule: {}\n"), "schedule.guard_hours", "missing required key"},
		{"section not a mapping", replace("schedule:\n  guard_hours: 20\n", "schedule: 20\n"), "schedule", "must be a mapping"},
		{"quoted number", replace("keep_daily: 7", `keep_daily: "7"`), "retention.keep_daily", "whole number"},
		{"yes is not a boolean", replace("enabled: true", "enabled: yes"), "host_snapshot.enabled", "true or false"},
		{"hex number", replace("keep_daily: 7", "keep_daily: 0x7"), "retention.keep_daily", "plain decimal"},
		{"null value", replace("guard_hours: 20", "guard_hours:"), "schedule.guard_hours", "whole number"},
		{"list expected", replace("sunday_vms: [203]", "sunday_vms: 203"), "guests.sunday_vms", "must be a list"},
		{"guard hours zero", replace("guard_hours: 20", "guard_hours: 0"), "schedule.guard_hours", "between 1 and 168"},
		{"guest id too small", replace("sunday_vms: [203]", "sunday_vms: [50]"), "guests.sunday_vms[0]", "outside the Proxmox range"},
		{"guest in two lists", replace("optional_vms: [117]", "optional_vms: [117, 114]"), "guests.optional_vms[1]", "already in guests.excluded_vms"},
		{"guest listed twice", replace("sunday_vms: [203]", "sunday_vms: [203, 203]"), "guests.sunday_vms[1]", "listed twice"},
		{"relative repo", replace("repo: /mnt/backup/borg", "repo: mnt/backup/borg"), "borg.repo", "absolute path"},
		{"trailing slash", replace("repo: /mnt/backup/borg", "repo: /mnt/backup/borg/"), "borg.repo", "absolute path"},
		{"dot dot segment", replace("repo: /mnt/backup/borg", "repo: /mnt/backup/../borg"), "borg.repo", "absolute path"},
		{"root path", replace("repo: /mnt/backup/borg", "repo: /"), "borg.repo", "filesystem root"},
		{"chunker mask out of range", replace(`"15,23,17,4095"`, `"15,23,24,4095"`), "borg.chunker_params", "mask bits"},
		{"chunker even window", replace(`"15,23,17,4095"`, `"15,23,17,4096"`), "borg.chunker_params", "odd number"},
		{"chunker wrong shape", replace(`"15,23,17,4095"`, `"15,23"`), "borg.chunker_params", "CHUNK_MIN_EXP"},
		{"chunker not numbers", replace(`"15,23,17,4095"`, `"a,b,c,d"`), "borg.chunker_params", "not a whole number"},
		{"retries too high", replace("create_retries: 2", "create_retries: 50"), "borg.create_retries", "between 0 and 10"},
		{"thin pool name", replace("name: pve/data", "name: data"), "thin_pool.name", "VG/LV"},
		{"thin pool percent", replace("min_free_percent: 15", "min_free_percent: 100"), "thin_pool.min_free_percent", "between 1 and 99"},
		{"no weekly or monthly retention", replace("  keep_weekly: 8\n  keep_monthly: 6", "  keep_weekly: 0\n  keep_monthly: 0"), "retention", "sunday_vms"},
		{"shared log and state path", replace("log_file: /var/log/pve-backup.log", "log_file: /var/lib/pve-backup/state.json"), "paths.state_file", "also used for paths.log_file"},
		{"state inside repo", replace("state_file: /var/lib/pve-backup/state.json", "state_file: /mnt/backup/borg/state.json"), "paths.state_file", "inside borg.repo"},
		{"scratch inside repo", replace("scratch_dir: /mnt/scratch/pve-backup", "scratch_dir: /mnt/backup/borg/scratch"), "vzdump.scratch_dir", "overlaps borg.repo"},
		{"rclone config inside scratch", replace("rclone_config: /root/.pve-backup/rclone.conf", "rclone_config: /mnt/scratch/pve-backup/rclone.conf"), "offsite.rclone_config", "inside vzdump.scratch_dir"},
		{"host path inside secret dir", replace("    - /etc/pve\n", "    - /etc/pve\n    - /root/.config/rclone\n"), "host_snapshot.paths[1]", "secret directory"},
		{"host path inside passphrase dir", replace("    - /etc/pve\n", "    - /etc/pve\n    - /root/.pve-backup/borg.passphrase\n"), "host_snapshot.paths[1]", "secret directory"},
		{"host path listed twice", replace("    - /etc/fstab\n", "    - /etc/fstab\n    - /etc/fstab\n"), "host_snapshot.paths[6]", "listed twice"},
		{"snapshot enabled without paths", replaceRegion("  paths:\n    - /etc/pve\n", "borg:", "  paths: []\n\n"), "host_snapshot.paths", "at least one path"},
		{"remote without colon", replace(`remote: "BorgEncDrive:"`, `remote: "BorgEncDrive"`), "offsite.remote", "rclone remote"},
		{"remote path with dot dot", replace(`remote: "BorgEncDrive:"`, `remote: "BorgEncDrive:a/.."`), "offsite.remote", "no . or .. segments"},
		{"replaced dir on other remote", replace(`replaced_dir: "BorgEncDrive:_replaced"`, `replaced_dir: "Other:_replaced"`), "offsite.replaced_dir", "folder inside BorgEncDrive:"},
		{"replaced dir is remote root", replace(`replaced_dir: "BorgEncDrive:_replaced"`, `replaced_dir: "BorgEncDrive:"`), "offsite.replaced_dir", "folder inside"},
		{"replaced dir with dot dot", replace(`replaced_dir: "BorgEncDrive:_replaced"`, `replaced_dir: "BorgEncDrive:_replaced/.."`), "offsite.replaced_dir", "no . or .. segments"},
		{"replaced dir with glob", replace(`replaced_dir: "BorgEncDrive:_replaced"`, `replaced_dir: "BorgEncDrive:_rep*"`), "offsite.replaced_dir", "may only contain"},
		{"chunk size with unit suffix", replace("upload_chunk_size: 64M", "upload_chunk_size: 64MB"), "offsite.upload_chunk_size", "64M"},
		{"webhook over http", replace("https://hooks.example.invalid", "http://hooks.example.invalid"), "notifications.webhook_url", "https"},
		{"webhook with credentials", replace("https://hooks.example.invalid", "https://user:pw@hooks.example.invalid"), "notifications.webhook_url", "username or password"},
		{"webhook not a string", replace(`webhook_url: "https://hooks.example.invalid/pve-backup"`, "webhook_url: 5"), "notifications.webhook_url", "must be a string"},
		{"unknown webhook policy", replace("webhook_policy: warn", "webhook_policy: sometimes"), "notifications.webhook_policy", "always, warn, fail"},
		{"anchor", replace("guests:\n", "guests: &g\n"), "guests", "anchors"},
		{"alias", both(replace("schedule:\n", "schedule: &g\n"), replace("  keep_monthly: 6\n", "  keep_monthly: *g\n")), "retention.keep_monthly", "aliases"},
		{"merge key", both(replace("guests:\n", "guests: &g\n"), replace("thin_pool:\n", "thin_pool:\n  <<: *g\n")), "thin_pool.<<", "merge keys"},
		{"second document", appendText("---\nguests: {}\n"), "", "exactly one YAML document"},
		{"syntax error", appendText("guests: [\n"), "", "YAML syntax"},
		{"empty", func(string) string { return "" }, "", "empty"},
		{"not a mapping", func(string) string { return "- 1\n" }, "", "mapping"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.mutate(exampleConfig(t))))
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("expected ValidationError, got %v", err)
			}
			for _, issue := range validation.Issues {
				if issue.Path == tc.wantPath && strings.Contains(issue.Message, tc.wantText) {
					return
				}
			}
			t.Fatalf("no issue at %q containing %q in:\n%v", tc.wantPath, tc.wantText, err)
		})
	}
}

func TestAllProblemsReportedAtOnce(t *testing.T) {
	text := exampleConfig(t)
	text = strings.Replace(text, "guard_hours: 20", "guard_hours: 0", 1)
	text = strings.Replace(text, "min_free_percent: 15", "min_free_percent: 0", 1)
	_, err := Parse([]byte(text))
	var validation *ValidationError
	if !errors.As(err, &validation) || len(validation.Issues) != 2 {
		t.Fatalf("expected 2 issues, got %v", err)
	}
}

func TestWebhookURLNeverAppearsInErrorsOrFormatting(t *testing.T) {
	const secretPart = "tok3n-s3cret"
	insecure := replace("https://hooks.example.invalid/pve-backup", "http://hooks.example.invalid/"+secretPart)(exampleConfig(t))
	_, err := Parse([]byte(insecure))
	if err == nil || strings.Contains(err.Error(), secretPart) {
		t.Fatalf("webhook URL leaked or not rejected: %v", err)
	}

	valid := replace("https://hooks.example.invalid/pve-backup", "https://hooks.example.invalid/"+secretPart)(exampleConfig(t))
	cfg, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if rendered := fmt.Sprintf(format, *cfg.Notifications); strings.Contains(rendered, secretPart) {
			t.Errorf("%s leaked webhook URL: %s", format, rendered)
		}
	}
	if marshalled, _ := cfg.Notifications.WebhookURL.MarshalText(); strings.Contains(string(marshalled), secretPart) {
		t.Error("MarshalText leaked webhook URL")
	}
}

func replace(old, replacement string) func(string) string {
	return func(text string) string {
		if !strings.Contains(text, old) {
			panic(fmt.Sprintf("example config has no %q", old))
		}
		return strings.Replace(text, old, replacement, 1)
	}
}

func appendText(extra string) func(string) string {
	return func(text string) string { return text + extra }
}

func replaceRegion(start, end, replacement string) func(string) string {
	return func(text string) string {
		from := strings.Index(text, start)
		to := strings.Index(text, end)
		if from < 0 || to < from {
			panic("region not found")
		}
		return text[:from] + replacement + text[to:]
	}
}

func both(first, second func(string) string) func(string) string {
	return func(text string) string { return second(first(text)) }
}
