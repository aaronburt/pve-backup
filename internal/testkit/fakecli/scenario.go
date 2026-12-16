package fakecli

import "strings"

const (
	EnvScenario   = "PVE_FAKE_SCENARIO"
	EnvLog        = "PVE_FAKE_LOG"
	NoRuleMatched = -1
	ExitUnmatched = 127
	ExitOnSIGTERM = 143
)

var RecordedEnvPrefixes = []string{"BORG_", "RCLONE_"}

type TermBehaviour string

const (
	ExitOnTerm TermBehaviour = ""
	IgnoreTerm TermBehaviour = "ignore"
)

type Scenario struct {
	Rules              []Rule `json:"rules"`
	FailUnmatchedCalls bool   `json:"fail_unmatched_calls"`
}

type Rule struct {
	Tool       string     `json:"tool"`
	ArgsPrefix string     `json:"args_prefix"`
	Responses  []Response `json:"responses"`
}

type Response struct {
	Stdout         string            `json:"stdout,omitempty"`
	Stderr         string            `json:"stderr,omitempty"`
	Exit           int               `json:"exit,omitempty"`
	RunForMS       int               `json:"run_for_ms,omitempty"`
	OnTerm         TermBehaviour     `json:"on_term,omitempty"`
	TermMarkerFile string            `json:"term_marker_file,omitempty"`
	WriteFiles     map[string]string `json:"write_files,omitempty"`
}

type Invocation struct {
	Tool        string            `json:"tool"`
	Args        []string          `json:"args"`
	RecordedEnv map[string]string `json:"recorded_env"`
	MatchedRule int               `json:"matched_rule"`
	PID         int               `json:"pid"`
}

func IsRecordedEnvKey(key string) bool {
	for _, prefix := range RecordedEnvPrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func MatchesArgsPrefix(args []string, prefix string) bool {
	line := strings.Join(args, " ")
	if !strings.HasPrefix(line, prefix) {
		return false
	}
	return prefix == "" || len(line) == len(prefix) || line[len(prefix)] == ' '
}
