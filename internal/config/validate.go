package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	MinGuestID          = 100
	MaxGuestID          = 999999999
	MaxRetries          = 10
	MaxGuardHours       = 168
	MaxRetentionCount   = 10000
	MaxMinFreeGB        = 1000000
	MaxReplacedDays     = 3650
	borgMinChunkExp     = 6
	borgMaxChunkExp     = 23
	borgMinWindowSize   = 63
	borgMaxWindowSize   = 65535
	chunkerParamsFields = 4
)

var (
	thinPoolName       = regexp.MustCompile(`^[A-Za-z0-9+_.][A-Za-z0-9+_.-]*/[A-Za-z0-9+_.][A-Za-z0-9+_.-]*$`)
	rcloneRemote       = regexp.MustCompile(`^([A-Za-z0-9_+@.][A-Za-z0-9_+@. -]*):(.*)$`)
	safeRemotePath     = regexp.MustCompile(`^[A-Za-z0-9_+@.,=-]+(/[A-Za-z0-9_+@.,=-]+)*$`)
	rcloneChunkSize    = regexp.MustCompile(`^[1-9][0-9]{0,5}[KMG]$`)
	allWebhookPolicies = []WebhookPolicy{WebhookAlways, WebhookWarn, WebhookFail}
)

func Validate(cfg *Config) error {
	var issues issueList
	validateGuests(cfg.Guests, &issues)
	validateHostSnapshot(cfg, &issues)
	validateBorg(cfg.Borg, &issues)
	validateVzdump(cfg.Vzdump, &issues)
	validateThinPool(cfg.ThinPool, &issues)
	validateRange("schedule.guard_hours", cfg.Schedule.GuardHours, 1, MaxGuardHours, &issues)
	validateRetention(cfg.Retention, &issues)
	validatePaths(cfg.Paths, &issues)
	validateOffsite(cfg.Offsite, &issues)
	validateNotifications(cfg.Notifications, &issues)
	validateLocations(cfg, &issues)
	return issues.err()
}

func validateGuests(g Guests, issues *issueList) {
	firstListByID := map[int]string{}
	for _, list := range []struct {
		path string
		ids  []int
	}{
		{"guests.excluded_vms", g.ExcludedVMs},
		{"guests.optional_vms", g.OptionalVMs},
		{"guests.sunday_vms", g.SundayVMs},
	} {
		for i, id := range list.ids {
			itemPath := fmt.Sprintf("%s[%d]", list.path, i)
			if id < MinGuestID || id > MaxGuestID {
				issues.add(itemPath, "guest ID %d is outside the Proxmox range %d-%d", id, MinGuestID, MaxGuestID)
				continue
			}
			if earlier, listed := firstListByID[id]; listed {
				if earlier == list.path {
					issues.add(itemPath, "guest %d is listed twice", id)
				} else {
					issues.add(itemPath, "guest %d is already in %s; a guest may appear in only one list", id, earlier)
				}
				continue
			}
			firstListByID[id] = list.path
		}
	}
}

func validateHostSnapshot(cfg *Config, issues *issueList) {
	h := cfg.HostSnapshot
	if h.Enabled && len(h.Paths) == 0 {
		issues.add("host_snapshot.paths", "must list at least one path when the snapshot is enabled")
	}
	secretDirs := append(append([]string(nil), AlwaysExcludedSecretDirs...),
		filepath.Dir(cfg.Borg.PassphraseFile), filepath.Dir(cfg.Offsite.RcloneConfig))
	seen := map[string]bool{}
	for i, p := range h.Paths {
		itemPath := fmt.Sprintf("host_snapshot.paths[%d]", i)
		if !validateAbsolutePath(itemPath, p, issues) {
			continue
		}
		if seen[p] {
			issues.add(itemPath, "%s is listed twice", p)
		}
		seen[p] = true
		for _, secret := range secretDirs {
			if filepath.IsAbs(secret) && secret != "/" && isWithin(p, secret) {
				issues.add(itemPath, "%s is inside the secret directory %s, which is never backed up", p, secret)
			}
		}
	}
}

func validateBorg(b Borg, issues *issueList) {
	validateAbsolutePath("borg.repo", b.Repo, issues)
	validateAbsolutePath("borg.passphrase_file", b.PassphraseFile, issues)
	if err := validateChunkerParams(b.ChunkerParams); err != nil {
		issues.add("borg.chunker_params", "%v", err)
	}
	validateRange("borg.create_retries", b.CreateRetries, 0, MaxRetries, issues)
}

func validateChunkerParams(params string) error {
	parts := strings.Split(strings.TrimPrefix(params, "buzhash,"), ",")
	if len(parts) != chunkerParamsFields {
		return fmt.Errorf("must be CHUNK_MIN_EXP,CHUNK_MAX_EXP,HASH_MASK_BITS,HASH_WINDOW_SIZE, got %q", params)
	}
	var values [chunkerParamsFields]int
	for i, part := range parts {
		if !decimalInteger.MatchString(part) {
			return fmt.Errorf("%q is not a whole number", part)
		}
		values[i], _ = strconv.Atoi(part)
	}
	minExp, maxExp, maskBits, window := values[0], values[1], values[2], values[3]
	switch {
	case minExp < borgMinChunkExp || maxExp > borgMaxChunkExp || minExp > maxExp:
		return fmt.Errorf("chunk size exponents must satisfy %d <= min <= max <= %d", borgMinChunkExp, borgMaxChunkExp)
	case maskBits < minExp || maskBits > maxExp:
		return fmt.Errorf("hash mask bits must be between the min and max chunk exponents")
	case window < borgMinWindowSize || window > borgMaxWindowSize || window%2 == 0:
		return fmt.Errorf("hash window size must be an odd number between %d and %d", borgMinWindowSize, borgMaxWindowSize)
	}
	return nil
}

func validateVzdump(v Vzdump, issues *issueList) {
	validateAbsolutePath("vzdump.scratch_dir", v.ScratchDir, issues)
	validateRange("vzdump.scratch_min_free_gb", v.ScratchMinFreeGB, 1, MaxMinFreeGB, issues)
	validateAbsolutePath("vzdump.tmpdir", v.TmpDir, issues)
	validateRange("vzdump.tmpdir_min_free_gb", v.TmpDirMinFreeGB, 1, MaxMinFreeGB, issues)
	validateRange("vzdump.retries", v.Retries, 0, MaxRetries, issues)
}

func validateThinPool(t ThinPool, issues *issueList) {
	if !thinPoolName.MatchString(t.Name) {
		issues.add("thin_pool.name", "must be VG/LV, for example pve/data, got %q", t.Name)
	}
	validateRange("thin_pool.min_free_percent", t.MinFreePercent, 1, 99, issues)
}

func validateRetention(r Retention, issues *issueList) {
	validateRange("retention.keep_daily", r.KeepDaily, 0, MaxRetentionCount, issues)
	validateRange("retention.keep_weekly", r.KeepWeekly, 0, MaxRetentionCount, issues)
	validateRange("retention.keep_monthly", r.KeepMonthly, 0, MaxRetentionCount, issues)
	if r.KeepWeekly+r.KeepMonthly < 1 {
		issues.add("retention", "keep_weekly or keep_monthly must be at least 1, or archives of sunday_vms would all be pruned")
	}
}

func validatePaths(p Paths, issues *issueList) {
	named := map[string]string{
		"paths.state_file":  p.StateFile,
		"paths.lock_file":   p.LockFile,
		"paths.log_file":    p.LogFile,
		"paths.report_file": p.ReportFile,
	}
	usedBy := map[string]string{}
	for _, key := range []string{"paths.lock_file", "paths.log_file", "paths.report_file", "paths.state_file"} {
		value := named[key]
		if !validateAbsolutePath(key, value, issues) {
			continue
		}
		if other, taken := usedBy[value]; taken {
			issues.add(key, "%s is also used for %s", value, other)
		}
		usedBy[value] = key
	}
}

func validateOffsite(o Offsite, issues *issueList) {
	remoteMatch := rcloneRemote.FindStringSubmatch(o.Remote)
	if remoteMatch == nil {
		issues.add("offsite.remote", "must be an rclone remote such as BorgEncDrive:, got %q", o.Remote)
	} else if remotePath := remoteMatch[2]; remotePath != "" && (!safeRemotePath.MatchString(remotePath) || hasDotSegment(remotePath)) {
		issues.add("offsite.remote", "path %q may only contain letters, digits and _+@.,=- separated by /, with no . or .. segments", remotePath)
	}
	if remoteMatch != nil {
		validateReplacedDir(o.Remote, remoteMatch[2], o.ReplacedDir, issues)
	}
	validateRange("offsite.replaced_retention_days", o.ReplacedRetentionDays, 1, MaxReplacedDays, issues)
	if !rcloneChunkSize.MatchString(o.UploadChunkSize) {
		issues.add("offsite.upload_chunk_size", "must be a size such as 64M (number followed by K, M or G), got %q", o.UploadChunkSize)
	}
	validateAbsolutePath("offsite.rclone_config", o.RcloneConfig, issues)
}

func validateReplacedDir(remote, remotePath, replacedDir string, issues *issueList) {
	prefix := remote
	if remotePath != "" {
		prefix += "/"
	}
	relative, inside := strings.CutPrefix(replacedDir, prefix)
	if !inside || relative == "" {
		issues.add("offsite.replaced_dir", "must be a folder inside %s, such as %s_replaced", remote, prefix)
		return
	}
	if !safeRemotePath.MatchString(relative) || hasDotSegment(relative) {
		issues.add("offsite.replaced_dir", "folder %q may only contain letters, digits and _+@.,=- separated by /, with no . or .. segments", relative)
	}
}

func ReplacedPathWithinRemote(o Offsite) string {
	match := rcloneRemote.FindStringSubmatch(o.Remote)
	if match == nil {
		return ""
	}
	prefix := o.Remote
	if match[2] != "" {
		prefix += "/"
	}
	return strings.TrimPrefix(o.ReplacedDir, prefix)
}

func validateNotifications(n *Notifications, issues *issueList) {
	if n == nil {
		return
	}
	known := false
	for _, policy := range allWebhookPolicies {
		known = known || n.WebhookPolicy == policy
	}
	if !known {
		issues.add("notifications.webhook_policy", "must be one of always, warn, fail, got %q", n.WebhookPolicy)
	}
	if n.WebhookURL.IsSet() {
		if problem := webhookURLProblem(n.WebhookURL.Reveal()); problem != "" {
			issues.add("notifications.webhook_url", "%s", problem)
		}
	}
}

func webhookURLProblem(raw string) string {
	parsed, err := url.Parse(raw)
	switch {
	case err != nil:
		return "is not a valid URL"
	case parsed.Scheme != "https":
		return "must use https"
	case parsed.Host == "":
		return "must include a host"
	case parsed.User != nil:
		return "must not embed a username or password"
	case parsed.Fragment != "":
		return "must not contain a #fragment"
	}
	return ""
}

func validateLocations(cfg *Config, issues *issueList) {
	storage := map[string]string{
		"borg.repo":          cfg.Borg.Repo,
		"vzdump.scratch_dir": cfg.Vzdump.ScratchDir,
		"vzdump.tmpdir":      cfg.Vzdump.TmpDir,
	}
	storageKeys := []string{"borg.repo", "vzdump.scratch_dir", "vzdump.tmpdir"}
	for i, a := range storageKeys {
		for _, b := range storageKeys[i+1:] {
			if overlaps(storage[a], storage[b]) {
				issues.add(b, "%s overlaps %s (%s)", storage[b], a, storage[a])
			}
		}
	}
	for key, value := range map[string]string{
		"borg.passphrase_file":  cfg.Borg.PassphraseFile,
		"offsite.rclone_config": cfg.Offsite.RcloneConfig,
		"paths.state_file":      cfg.Paths.StateFile,
		"paths.lock_file":       cfg.Paths.LockFile,
		"paths.log_file":        cfg.Paths.LogFile,
		"paths.report_file":     cfg.Paths.ReportFile,
	} {
		for _, storageKey := range storageKeys {
			if isAbsoluteClean(value) && isAbsoluteClean(storage[storageKey]) && isWithin(value, storage[storageKey]) {
				issues.add(key, "%s must not be inside %s (%s)", value, storageKey, storage[storageKey])
			}
		}
	}
}

func validateRange(path string, value, low, high int, issues *issueList) {
	if value < low || value > high {
		issues.add(path, "must be between %d and %d, got %d", low, high, value)
	}
}

func validateAbsolutePath(path, value string, issues *issueList) bool {
	if !isAbsoluteClean(value) {
		issues.add(path, "must be an absolute path without . or .. segments or trailing slashes, got %q", value)
		return false
	}
	if value == "/" {
		issues.add(path, "must not be the filesystem root")
		return false
	}
	return true
}

func isAbsoluteClean(p string) bool {
	return p != "" && filepath.IsAbs(p) && filepath.Clean(p) == p && !strings.ContainsAny(p, "\x00\n\r")
}

func hasDotSegment(p string) bool {
	for _, segment := range strings.Split(p, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

func isWithin(child, parent string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

func overlaps(a, b string) bool {
	if !isAbsoluteClean(a) || !isAbsoluteClean(b) {
		return false
	}
	return isWithin(a, b) || isWithin(b, a)
}
