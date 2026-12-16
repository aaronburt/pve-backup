package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aaronburt/pve-backup/internal/testkit/fakecli"
)

const exitHarnessFailure = 126

func main() {
	os.Exit(run())
}

func run() int {
	tool := filepath.Base(os.Args[0])
	args := os.Args[1:]

	scenario, err := loadScenario(os.Getenv(fakecli.EnvScenario))
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakecli: %v\n", err)
		return exitHarnessFailure
	}

	ruleIndex := bestMatchingRule(scenario.Rules, tool, args)
	earlierMatches, err := recordInvocation(os.Getenv(fakecli.EnvLog), tool, args, ruleIndex)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakecli: log: %v\n", err)
		return exitHarnessFailure
	}

	if ruleIndex == fakecli.NoRuleMatched {
		if scenario.FailUnmatchedCalls {
			fmt.Fprintf(os.Stderr, "fakecli: unexpected call: %s %s\n", tool, strings.Join(args, " "))
			return fakecli.ExitUnmatched
		}
		return 0
	}
	responses := scenario.Rules[ruleIndex].Responses
	if len(responses) == 0 {
		return 0
	}
	return respond(responses[min(earlierMatches, len(responses)-1)], args)
}

func loadScenario(path string) (fakecli.Scenario, error) {
	var scenario fakecli.Scenario
	if path == "" {
		return scenario, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return scenario, fmt.Errorf("read scenario: %w", err)
	}
	if err := json.Unmarshal(raw, &scenario); err != nil {
		return scenario, fmt.Errorf("parse scenario: %w", err)
	}
	return scenario, nil
}

func bestMatchingRule(rules []fakecli.Rule, tool string, args []string) int {
	best, bestPrefixLen := fakecli.NoRuleMatched, -1
	for i, rule := range rules {
		if rule.Tool == tool && fakecli.MatchesArgsPrefix(args, rule.ArgsPrefix) && len(rule.ArgsPrefix) > bestPrefixLen {
			best, bestPrefixLen = i, len(rule.ArgsPrefix)
		}
	}
	return best
}

func recordInvocation(logPath, tool string, args []string, ruleIndex int) (earlierMatches int, err error) {
	if logPath == "" {
		return 0, nil
	}
	log, err := os.OpenFile(logPath, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	if err := syscall.Flock(int(log.Fd()), syscall.LOCK_EX); err != nil {
		return 0, err
	}
	if ruleIndex != fakecli.NoRuleMatched {
		lines := bufio.NewScanner(log)
		lines.Buffer(make([]byte, 1<<20), 1<<24)
		for lines.Scan() {
			var earlier fakecli.Invocation
			if json.Unmarshal(lines.Bytes(), &earlier) == nil && earlier.MatchedRule == ruleIndex {
				earlierMatches++
			}
		}
	}
	recordedEnv := map[string]string{}
	for _, kv := range os.Environ() {
		key, value, _ := strings.Cut(kv, "=")
		if fakecli.IsRecordedEnvKey(key) {
			recordedEnv[key] = value
		}
	}
	line, err := json.Marshal(fakecli.Invocation{Tool: tool, Args: args, RecordedEnv: recordedEnv, MatchedRule: ruleIndex, PID: os.Getpid()})
	if err != nil {
		return 0, err
	}
	_, err = log.Write(append(line, '\n'))
	return earlierMatches, err
}

func respond(response fakecli.Response, args []string) int {
	for pathTemplate, content := range response.WriteFiles {
		path := expandArgPlaceholders(pathTemplate, args)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			fmt.Fprintf(os.Stderr, "fakecli: %v\n", err)
			return exitHarnessFailure
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "fakecli: %v\n", err)
			return exitHarnessFailure
		}
	}
	if response.RunForMS > 0 && runUntilTerminated(response) {
		return fakecli.ExitOnSIGTERM
	}
	fmt.Fprint(os.Stdout, response.Stdout)
	fmt.Fprint(os.Stderr, response.Stderr)
	return response.Exit
}

func runUntilTerminated(response fakecli.Response) (terminated bool) {
	terms := make(chan os.Signal, 1)
	if response.OnTerm == fakecli.IgnoreTerm {
		signal.Ignore(syscall.SIGTERM)
	} else {
		signal.Notify(terms, syscall.SIGTERM)
	}
	select {
	case <-terms:
		if response.TermMarkerFile != "" {
			_ = os.WriteFile(response.TermMarkerFile, []byte("term\n"), 0o600)
		}
		return true
	case <-time.After(time.Duration(response.RunForMS) * time.Millisecond):
		return false
	}
}

func expandArgPlaceholders(template string, args []string) string {
	var out strings.Builder
	rest := template
	for {
		start := strings.Index(rest, "{")
		end := strings.Index(rest, "}")
		if start < 0 || end < start {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:start])
		out.WriteString(placeholderValue(rest[start+1:end], args))
		rest = rest[end+1:]
	}
}

func placeholderValue(placeholder string, args []string) string {
	if position, ok := strings.CutPrefix(placeholder, "arg:"); ok {
		if n, err := strconv.Atoi(position); err == nil && n >= 0 && n < len(args) {
			return args[n]
		}
		return ""
	}
	if flag, ok := strings.CutPrefix(placeholder, "flag:"); ok {
		for i, arg := range args {
			if arg == flag && i+1 < len(args) {
				return args[i+1]
			}
			if value, ok := strings.CutPrefix(arg, flag+"="); ok {
				return value
			}
		}
	}
	return ""
}
