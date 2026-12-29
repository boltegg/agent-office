package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/alexpalyan/agent-office/internal/config"
	"github.com/alexpalyan/agent-office/internal/hook"
)

func teamClient() *hook.Client {
	rt := config.LoadRuntime()
	return hook.NewClient(rt.HomeDir, rt.Port)
}

func teamDo(c *hook.Client, method, path string, payload any, timeout time.Duration) ([]byte, int, error) {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
	}
	status, resp, err := c.DoSigned(method, path, body, timeout)
	if err != nil {
		return nil, 0, err
	}
	return resp, status, nil
}

func printJSONOrDie(data []byte, status int) {
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		fmt.Fprintln(os.Stderr, strings.TrimSpace(string(data)))
		os.Exit(1)
	}
	var pretty any
	if json.Unmarshal(data, &pretty) == nil {
		if formatted, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			fmt.Println(string(formatted))
			return
		}
	}
	fmt.Println(strings.TrimSpace(string(data)))
}

func runProjectCLI(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: agent-office project <list|add|archive>")
		os.Exit(2)
	}
	c := teamClient()
	switch args[0] {
	case "list":
		resp, status, err := teamDo(c, http.MethodGet, "/projects", nil, 5*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "project list failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)
	case "add":
		fs := flag.NewFlagSet("project add", flag.ExitOnError)
		name := fs.String("name", "", "Optional project name")
		agent := fs.String("agent", "", "Default agent (default: agy)")
		model := fs.String("model", "", "Default model (default: gemini-4-neon-high)")
		_ = fs.Parse(args[1:])
		cwd := ""
		if fs.NArg() > 0 {
			cwd = fs.Arg(0)
		} else {
			cwd, _ = os.Getwd()
		}
		resp, status, err := teamDo(c, http.MethodPost, "/projects", map[string]string{
			"cwd":          cwd,
			"name":         *name,
			"defaultAgent": *agent,
			"defaultModel": *model,
		}, 5*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "project add failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)
	case "archive":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: agent-office project archive <projectId>")
			os.Exit(2)
		}
		resp, status, err := teamDo(c, http.MethodDelete, "/projects/"+url.PathEscape(args[1]), nil, 5*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "project archive failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)
	default:
		fmt.Fprintf(os.Stderr, "Unknown project command: %s\n", args[0])
		os.Exit(2)
	}
}

func runTeamCLI(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: agent-office team <roster|hire|assign|status|wait|dismiss> --project <id> ...")
		os.Exit(2)
	}
	c := teamClient()
	defaultProject := os.Getenv("AGENT_OFFICE_PROJECT_ID")

	switch args[0] {
	case "roster":
		fs := flag.NewFlagSet("team roster", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		_ = fs.Parse(args[1:])
		if *proj == "" {
			fmt.Fprintln(os.Stderr, "--project is required")
			os.Exit(2)
		}
		resp, status, err := teamDo(c, http.MethodGet, "/projects/"+url.PathEscape(*proj)+"/members", nil, 5*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "team roster failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)

	case "hire":
		fs := flag.NewFlagSet("team hire", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		role := fs.String("role", "", "Role: manager, developer, marketer, reviewer, tester")
		name := fs.String("name", "", "Optional display name")
		scope := fs.String("scope", "", "Relative subdirectory scope (required for multiple developers)")
		agent := fs.String("agent", "", "Agent CLI override")
		model := fs.String("model", "", "Model override")
		task := fs.String("task", "", "Optional first task")
		_ = fs.Parse(args[1:])
		if *proj == "" || *role == "" {
			fmt.Fprintln(os.Stderr, "--project and --role are required")
			os.Exit(2)
		}
		hiredBy := os.Getenv("AGENT_OFFICE_ROLE")
		if hiredBy == "" {
			hiredBy = "cli"
		}
		resp, status, err := teamDo(c, http.MethodPost, "/projects/"+url.PathEscape(*proj)+"/members", map[string]string{
			"role":    *role,
			"name":    *name,
			"scope":   *scope,
			"agent":   *agent,
			"model":   *model,
			"task":    *task,
			"hiredBy": hiredBy,
		}, 10*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "team hire failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)

	case "assign":
		fs := flag.NewFlagSet("team assign", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		to := fs.String("to", "", "Target memberId or role (defaults to team-lead)")
		title := fs.String("title", "", "Optional short task title")
		task := fs.String("task", "", "Task description")
		scope := fs.String("scope", "", "Optional relative subdirectory scope")
		_ = fs.Parse(args[1:])
		if *proj == "" || strings.TrimSpace(*task) == "" {
			fmt.Fprintln(os.Stderr, "--project and --task are required")
			os.Exit(2)
		}
		createdBy := os.Getenv("AGENT_OFFICE_ROLE")
		if createdBy == "" {
			createdBy = "cli"
		}
		resp, status, err := teamDo(c, http.MethodPost, "/projects/"+url.PathEscape(*proj)+"/tasks", map[string]string{
			"to":          *to,
			"title":       *title,
			"description": *task,
			"scope":       *scope,
			"createdBy":   createdBy,
		}, 10*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "team assign failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)

	case "status":
		fs := flag.NewFlagSet("team status", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		taskID := fs.String("task", "", "Optional task ID")
		_ = fs.Parse(args[1:])
		if *proj == "" {
			fmt.Fprintln(os.Stderr, "--project is required")
			os.Exit(2)
		}
		route := "/projects/" + url.PathEscape(*proj) + "/tasks"
		if *taskID != "" {
			route += "?taskId=" + url.QueryEscape(*taskID)
		}
		resp, status, err := teamDo(c, http.MethodGet, route, nil, 5*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "team status failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)

	case "wait":
		fs := flag.NewFlagSet("team wait", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		taskID := fs.String("task", "", "Task ID")
		timeout := fs.Duration("timeout", 10*time.Minute, "Wait timeout")
		_ = fs.Parse(args[1:])
		if *proj == "" || *taskID == "" {
			fmt.Fprintln(os.Stderr, "--project and --task are required")
			os.Exit(2)
		}
		deadline := time.Now().Add(*timeout)
		route := "/projects/" + url.PathEscape(*proj) + "/tasks?taskId=" + url.QueryEscape(*taskID)
		for {
			resp, status, err := teamDo(c, http.MethodGet, route, nil, 5*time.Second)
			if err != nil {
				fmt.Fprintf(os.Stderr, "team wait failed: %v\n", err)
				os.Exit(1)
			}
			if status != http.StatusOK {
				printJSONOrDie(resp, status)
			}
			var parsed struct {
				Task struct {
					Status string `json:"status"`
				} `json:"task"`
			}
			if json.Unmarshal(resp, &parsed) == nil && (parsed.Task.Status == "done" || parsed.Task.Status == "failed") {
				printJSONOrDie(resp, status)
				if parsed.Task.Status == "failed" {
					os.Exit(1)
				}
				return
			}
			if time.Now().After(deadline) {
				fmt.Fprintf(os.Stderr, "timed out waiting for task %s\n", *taskID)
				os.Exit(1)
			}
			time.Sleep(1 * time.Second)
		}

	case "dismiss":
		fs := flag.NewFlagSet("team dismiss", flag.ExitOnError)
		proj := fs.String("project", defaultProject, "Project ID")
		member := fs.String("member", "", "Member ID")
		_ = fs.Parse(args[1:])
		if *proj == "" || *member == "" {
			fmt.Fprintln(os.Stderr, "--project and --member are required")
			os.Exit(2)
		}
		route := "/projects/" + url.PathEscape(*proj) + "/members/" + url.PathEscape(*member) + "/dismiss"
		resp, status, err := teamDo(c, http.MethodPost, route, map[string]any{}, 10*time.Second)
		if err != nil {
			fmt.Fprintf(os.Stderr, "team dismiss failed: %v\n", err)
			os.Exit(1)
		}
		printJSONOrDie(resp, status)

	default:
		fmt.Fprintf(os.Stderr, "Unknown team command: %s\n", args[0])
		os.Exit(2)
	}
}
