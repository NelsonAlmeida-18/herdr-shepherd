package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const mergeTTL = 30 * time.Second

var (
	prURLRe  = regexp.MustCompile(`^https://([A-Za-z0-9.-]+)/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+)/pull/(\d+)$`)
	todoRe   = regexp.MustCompile(`(?m)^\s*[-*]\s+\[ \]`)
	errNoPR  = errors.New("no pull request")
	threadsQ = `query($o:String!,$n:String!,$p:Int!){repository(owner:$o,name:$n){pullRequest(number:$p){reviewThreads(first:100){nodes{isResolved}}}}}`
)

type mergeCache struct {
	mu sync.Mutex
	m  map[string]mergeEntry
}

type mergeEntry struct {
	at  time.Time
	val map[string]any
}

// ghRun runs the GitHub CLI read-only in the repo, with the same repo-config lockdown as git.
func ghRun(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "HOME=" + os.Getenv("HOME"), "GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && strings.Contains(string(ee.Stderr), "no pull requests found") {
			return nil, errNoPR
		}
	}
	return out, err
}

type ghCheck struct {
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
}

func checkState(c ghCheck) string {
	switch strings.ToUpper(firstNonEmpty(c.Conclusion, c.State, c.Status)) {
	case "SUCCESS", "NEUTRAL":
		return "pass"
	case "SKIPPED":
		return "skipped"
	case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return "fail"
	}
	return "pending"
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// mergeStatus summarises whether the current branch's pull request can be merged: CI, review threads and
// unchecked task-list items in its description. Nothing here changes anything on GitHub.
func mergeStatus(run func(string, ...string) ([]byte, error), root string) (map[string]any, error) {
	out, err := run(root, "pr", "view", "--json", "number,title,url,state,isDraft,mergeable,reviewDecision,statusCheckRollup,body")
	if errors.Is(err, errNoPR) {
		return map[string]any{"pr": nil}, nil
	}
	if err != nil {
		return nil, err
	}
	var pr struct {
		Number         int       `json:"number"`
		Title          string    `json:"title"`
		URL            string    `json:"url"`
		State          string    `json:"state"`
		IsDraft        bool      `json:"isDraft"`
		Mergeable      string    `json:"mergeable"`
		ReviewDecision string    `json:"reviewDecision"`
		Checks         []ghCheck `json:"statusCheckRollup"`
		Body           string    `json:"body"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return nil, err
	}
	m := prURLRe.FindStringSubmatch(pr.URL)
	if m == nil {
		return nil, errors.New("unexpected pull request url")
	}
	checks := []map[string]string{}
	counts := map[string]int{}
	for _, c := range pr.Checks {
		st := checkState(c)
		counts[st]++
		if len(checks) < 50 {
			checks = append(checks, map[string]string{"name": clip(cleanScreen(firstNonEmpty(c.Name, c.Context)), 80), "state": st})
		}
	}
	threads := -1 // unknown when the GraphQL call fails
	if tout, err := run(root, "api", "graphql", "--hostname", m[1], "-f", "query="+threadsQ, "-F", "o="+m[2], "-F", "n="+m[3], "-F", "p="+m[4]); err == nil {
		var t struct {
			Data struct {
				Repository struct {
					PullRequest struct {
						ReviewThreads struct {
							Nodes []struct {
								IsResolved bool `json:"isResolved"`
							} `json:"nodes"`
						} `json:"reviewThreads"`
					} `json:"pullRequest"`
				} `json:"repository"`
			} `json:"data"`
		}
		if json.Unmarshal(tout, &t) == nil {
			threads = 0
			for _, n := range t.Data.Repository.PullRequest.ReviewThreads.Nodes {
				if !n.IsResolved {
					threads++
				}
			}
		}
	}
	todos := len(todoRe.FindAllString(pr.Body, -1))
	var blockers []string
	add := func(cond bool, s string) {
		if cond {
			blockers = append(blockers, s)
		}
	}
	add(pr.State != "OPEN", "Pull request is "+strings.ToLower(pr.State))
	add(pr.IsDraft, "Still a draft")
	add(counts["fail"] > 0, strconv.Itoa(counts["fail"])+" failing check(s)")
	add(counts["pending"] > 0, strconv.Itoa(counts["pending"])+" check(s) still running")
	add(pr.ReviewDecision == "CHANGES_REQUESTED", "Changes requested")
	add(threads > 0, strconv.Itoa(threads)+" unresolved review thread(s)")
	add(todos > 0, strconv.Itoa(todos)+" unchecked to-do(s) in the description")
	add(pr.Mergeable == "CONFLICTING", "Merge conflicts")
	return map[string]any{"pr": map[string]any{
		"number": pr.Number, "title": clip(cleanScreen(pr.Title), 200), "url": pr.URL, "state": pr.State, "draft": pr.IsDraft,
		"review": pr.ReviewDecision, "mergeable": pr.Mergeable, "checks": checks, "check_counts": counts,
		"unresolved_threads": threads, "open_todos": todos, "blockers": blockers, "ready": len(blockers) == 0 && threads >= 0,
	}}, nil
}

func (s *server) merge(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	root, ok := s.repoRoot(w, r)
	if !ok {
		return nil
	}
	s.mergeC.mu.Lock()
	if e, hit := s.mergeC.m[root]; hit && s.now().Sub(e.at) < mergeTTL {
		s.mergeC.mu.Unlock()
		writeJSON(w, 200, e.val)
		return map[string]any{"cached": true}
	}
	s.mergeC.mu.Unlock()
	run := s.gh
	if run == nil {
		run = ghRun
	}
	val, err := mergeStatus(run, root)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "github_unavailable"})
		return nil
	}
	s.mergeC.mu.Lock()
	if s.mergeC.m == nil || len(s.mergeC.m) > 50 {
		s.mergeC.m = map[string]mergeEntry{}
	}
	s.mergeC.m[root] = mergeEntry{s.now(), val}
	s.mergeC.mu.Unlock()
	writeJSON(w, 200, val)
	return nil
}
