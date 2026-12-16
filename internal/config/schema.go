package config

const DefaultPath = "/etc/pve-backup.yaml"

type Config struct {
	Guests        Guests         `yaml:"guests"`
	HostSnapshot  HostSnapshot   `yaml:"host_snapshot"`
	Borg          Borg           `yaml:"borg"`
	Vzdump        Vzdump         `yaml:"vzdump"`
	ThinPool      ThinPool       `yaml:"thin_pool"`
	Schedule      Schedule       `yaml:"schedule"`
	Retention     Retention      `yaml:"retention"`
	Paths         Paths          `yaml:"paths"`
	Offsite       Offsite        `yaml:"offsite"`
	Notifications *Notifications `yaml:"notifications,omitempty"`
}

type Guests struct {
	ExcludedVMs []int `yaml:"excluded_vms"`
	OptionalVMs []int `yaml:"optional_vms"`
	SundayVMs   []int `yaml:"sunday_vms"`
}

type HostSnapshot struct {
	Enabled bool     `yaml:"enabled"`
	Paths   []string `yaml:"paths"`
}

type Borg struct {
	Repo           string `yaml:"repo"`
	PassphraseFile string `yaml:"passphrase_file"`
	ChunkerParams  string `yaml:"chunker_params"`
	CreateRetries  int    `yaml:"create_retries"`
}

type Vzdump struct {
	ScratchDir       string `yaml:"scratch_dir"`
	ScratchMinFreeGB int    `yaml:"scratch_min_free_gb"`
	TmpDir           string `yaml:"tmpdir"`
	TmpDirMinFreeGB  int    `yaml:"tmpdir_min_free_gb"`
	Retries          int    `yaml:"retries"`
}

type ThinPool struct {
	Name           string `yaml:"name"`
	MinFreePercent int    `yaml:"min_free_percent"`
}

type Schedule struct {
	GuardHours int `yaml:"guard_hours"`
}

type Retention struct {
	KeepDaily   int `yaml:"keep_daily"`
	KeepWeekly  int `yaml:"keep_weekly"`
	KeepMonthly int `yaml:"keep_monthly"`
}

type Paths struct {
	StateFile  string `yaml:"state_file"`
	LockFile   string `yaml:"lock_file"`
	LogFile    string `yaml:"log_file"`
	ReportFile string `yaml:"report_file"`
}

type Offsite struct {
	Remote                string `yaml:"remote"`
	ReplacedDir           string `yaml:"replaced_dir"`
	ReplacedRetentionDays int    `yaml:"replaced_retention_days"`
	UploadChunkSize       string `yaml:"upload_chunk_size"`
	RcloneConfig          string `yaml:"rclone_config"`
}

type WebhookPolicy string

const (
	WebhookAlways WebhookPolicy = "always"
	WebhookWarn   WebhookPolicy = "warn"
	WebhookFail   WebhookPolicy = "fail"
)

type Notifications struct {
	WebhookURL    Secret        `yaml:"webhook_url,omitempty"`
	WebhookPolicy WebhookPolicy `yaml:"webhook_policy"`
}

var AlwaysExcludedSecretDirs = []string{
	"/root/.pve-backup",
	"/root/.disaster_recovery",
	"/root/.config/rclone",
}
