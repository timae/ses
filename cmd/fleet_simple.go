package cmd

// The simple fleet surface: init / invite / join to get in, `ses ask` to hand
// work off, `ses away` / `ses back` to lend this machine, and `ses fleet`
// (no arguments) for an overview. The older, flag-heavy commands (login,
// board, enqueue, tasks) still work but are hidden from help.

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/timae/ses/internal/db"
	"github.com/timae/ses/internal/fleet"
	"github.com/timae/ses/internal/fleetclient"
	"github.com/timae/ses/internal/model"
	"github.com/timae/ses/internal/redact"
	"github.com/timae/ses/internal/resume"
)

// --- init / invite / join -------------------------------------------------------

var (
	initAdminToken string
	initEmail      string
	inviteAdmin    bool
	joinName       string
)

var fleetInitCmd = &cobra.Command{
	Use:   "init <coordinator-url>",
	Short: "Connect to a fleet coordinator you deployed, as its first admin",
	Long: `Run once after deploying the coordinator. Uses its admin token
(FLEET_ADMIN_TOKEN, or --admin-token) to make you a fleet admin on this
machine. Then invite people with 'ses fleet invite <email>'.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		url := strings.TrimRight(args[0], "/")
		token := initAdminToken
		if token == "" {
			token = os.Getenv("FLEET_ADMIN_TOKEN")
		}
		if token == "" {
			fmt.Print("Coordinator admin token: ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			token = strings.TrimSpace(line)
		}
		email := initEmail
		if email == "" {
			email = gitConfigEmail()
		}
		if email == "" {
			return fmt.Errorf("pass --email: couldn't read it from git config user.email")
		}
		code, err := fleetclient.New(fleetclient.Config{URL: url, Key: token}).Invite(email, true)
		if err != nil {
			return fmt.Errorf("creating your admin seat: %w", err)
		}
		return joinFleet(url, code, "")
	},
}

var fleetInviteCmd = &cobra.Command{
	Use:   "invite <email>",
	Short: "Create a one-time join link for a teammate (admins)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := fleetclient.Load()
		if err != nil {
			return err
		}
		code, err := c.Invite(args[0], inviteAdmin)
		if err != nil {
			return err
		}
		fmt.Printf("Send this to %s (valid 7 days, works once):\n\n  ses fleet join %s\n\n", args[0], c.JoinURL(code))
		fmt.Println("Re-inviting someone who already joined gives them a new key; the old one stops working.")
		return nil
	},
}

var fleetJoinCmd = &cobra.Command{
	Use:   "join <join-link>",
	Short: "Join a fleet with the link from your invite",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		base, code, err := fleetclient.ParseJoinURL(args[0])
		if err != nil {
			return err
		}
		return joinFleet(base, code, joinName)
	},
}

func joinFleet(base, code, name string) error {
	key, user, err := fleetclient.Join(base, code, name)
	if err != nil {
		return err
	}
	if err := fleetclient.SaveConfig(fleetclient.Config{URL: base, Key: key}); err != nil {
		return err
	}
	// First heartbeat so this seat shows up for the team straight away.
	if err := fleetclient.MaybeHeartbeat(store, rootVersion(), fleet.WorkerStatus{State: "off"}); err != nil {
		fmt.Fprintf(os.Stderr, "joined, but the first heartbeat failed: %v\n", err)
	}
	role := "member"
	if user.IsAdmin {
		role = "admin"
	}
	color.New(color.FgGreen).Printf("Joined %s as %s (%s).\n", base, user.Email, role)
	fmt.Println(`
  ses ask "…"            hand a task to a teammate's idle machine (run it inside the repo)
  ses away --until mon   lend this machine while you're out; ses back to stop
  ses fleet              see who's away and how your requests are doing`)
	return nil
}

func gitConfigEmail() string {
	out, err := exec.Command("git", "config", "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// --- overview: `ses fleet` --------------------------------------------------------

func fleetOverview() error {
	c, err := fleetclient.Load()
	if err != nil {
		return err
	}
	me, err := c.Me()
	if err != nil {
		return err
	}
	seats, err := c.Capacity()
	if err != nil {
		return err
	}
	tasks, err := c.ListTasks("", true)
	if err != nil {
		return err
	}

	bold := color.New(color.Bold).SprintFunc()
	dim := color.New(color.Faint).SprintFunc()
	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()
	red := color.New(color.FgRed).SprintFunc()

	fmt.Printf("%s %s %s\n\n", bold("Fleet"), c.URL(), dim("(you: "+me.Email+")"))

	fmt.Println(bold("Away and taking tasks"))
	away := 0
	for _, s := range seats {
		if s.WorkerState != "idle" && s.WorkerState != "running" {
			continue
		}
		away++
		state := green("free")
		if s.WorkerState == "running" {
			state = yellow("busy")
		}
		seen := ""
		if t, err := time.Parse(time.RFC3339, s.LastSeen); err == nil {
			seen = dim("seen " + formatAge(time.Since(t)))
		}
		fmt.Printf("  %-30s %-6s %s\n", s.Email, state, seen)
	}
	if away == 0 {
		fmt.Println(dim("  Nobody right now. Queued tasks wait until someone runs `ses away`."))
	}

	fmt.Printf("\n%s\n", bold("Your requests"))
	if len(tasks) == 0 {
		fmt.Println(dim(`  None yet. Inside a repo: ses ask "what you need done"`))
	}
	for i, t := range tasks {
		if i == 10 {
			fmt.Println(dim(fmt.Sprintf("  … %d more: ses fleet tasks --mine", len(tasks)-10)))
			break
		}
		status := t.Status
		switch t.Status {
		case fleet.StatusDone:
			status = green(t.Status)
		case fleet.StatusFailed, fleet.StatusExpired, fleet.StatusCanceled:
			status = red(t.Status)
		case fleet.StatusClaimed, fleet.StatusRunning:
			status = yellow(t.Status)
		}
		when := ""
		if ts, err := time.Parse(time.RFC3339, t.CreatedAt); err == nil {
			when = formatAge(time.Since(ts))
		}
		fmt.Printf("  %-8s %-9s %s %s\n", status, when, truncate(t.Title, 50), dim(shortTaskID(t.ID)))
		switch {
		case t.ResultBranch != "" && t.Status == fleet.StatusDone:
			fmt.Printf("  %s branch %s\n", dim("         →"), t.ResultBranch)
			if t.Summary != "" {
				fmt.Printf("  %s %s\n", dim("          "), dim(firstLine(t.Summary, 70)))
			}
		case t.ClaimedBy != "" && (t.Status == fleet.StatusRunning || t.Status == fleet.StatusClaimed):
			fmt.Printf("  %s %s\n", dim("         →"), dim("on "+t.ClaimedBy+"'s machine"))
		case t.Error != "":
			fmt.Printf("  %s %s\n", dim("         →"), truncate(t.Error, 70))
		}
	}
	fmt.Printf("\n%s\n", dim("Details: ses fleet task <id> · cancel: ses fleet cancel <id>"))
	return nil
}

func shortTaskID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// --- ses ask --------------------------------------------------------------------

var (
	askRepo      string
	askBranch    string
	askSession   string
	askNoContext bool
	askBudget    int64
	askTitle     string
	askTurns     int
)

var askCmd = &cobra.Command{
	Use:   `ask "<what you need done>"`,
	Short: "Hand a task to a teammate's idle machine (experimental, fleet)",
	Long: `Run inside the repo you're working in. ses fills in the rest:
the repo (git remote), the branch to start from (your current, pushed
branch) and context from your latest session in this project, redacted
like a share. A teammate in away mode picks it up, runs it, and pushes a
result branch; the ses daemon notifies you when it's done.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		prompt := strings.TrimSpace(strings.Join(args, " "))
		if prompt == "" {
			return fmt.Errorf("say what you need done")
		}
		c, err := fleetclient.Load()
		if err != nil {
			return err
		}

		top, err := gitOut("", "rev-parse", "--show-toplevel")
		if err != nil && askRepo == "" {
			return fmt.Errorf("run this inside a git repository (or pass --repo)")
		}
		repo := askRepo
		if repo == "" {
			if repo, err = gitOut(top, "remote", "get-url", "origin"); err != nil {
				return fmt.Errorf("this repo has no 'origin' remote a teammate could clone (or pass --repo)")
			}
		}

		branch := askBranch
		if branch == "" && top != "" {
			branch = upstreamBranch(top)
		}

		title := askTitle
		if title == "" {
			title = firstLine(prompt, 60)
		}

		contextBlob, from := "", ""
		if !askNoContext {
			contextBlob, from, err = askContext(top, askSession)
			if err != nil {
				fmt.Fprintf(os.Stderr, "note: no session context attached: %v\n", err)
			}
		}

		t, err := c.Enqueue(fleet.EnqueueRequest{
			Title:            title,
			Prompt:           prompt,
			RepoURL:          repo,
			BaseBranch:       branch,
			Context:          contextBlob,
			MaxTokens:        askBudget,
			MaxTurns:         askTurns,
			ExpiresInSeconds: int64((7 * 24 * time.Hour).Seconds()),
		})
		if err != nil {
			return err
		}

		color.New(color.FgGreen).Printf("Asked the fleet: %s\n", title)
		fmt.Printf("  repo     %s\n", fleet.CanonicalRepo(repo))
		if branch != "" {
			fmt.Printf("  from     %s\n", branch)
		}
		if from != "" {
			fmt.Printf("  context  session %s\n", from)
		}
		fmt.Printf("  task     %s\n\n", shortTaskID(t.ID))
		fmt.Println("You'll get a notification when a result branch is ready (with the daemon running).")
		fmt.Println("Check any time with: ses fleet")
		return nil
	},
}

func gitOut(dir string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	if dir != "" {
		c.Dir = dir
	}
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// upstreamBranch returns the remote branch the worker should start from:
// the current branch's upstream, with a warning about unpushed work.
func upstreamBranch(top string) string {
	up, err := gitOut(top, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		cur, _ := gitOut(top, "rev-parse", "--abbrev-ref", "HEAD")
		fmt.Fprintf(os.Stderr, "note: branch %q isn't pushed; the worker starts from the repo's default branch.\n", cur)
		return ""
	}
	if n, err := gitOut(top, "rev-list", "--count", "@{u}..HEAD"); err == nil && n != "0" {
		fmt.Fprintf(os.Stderr, "note: %s local commit(s) aren't pushed; the worker only sees %s.\n", n, up)
	}
	if dirty, _ := gitOut(top, "status", "--porcelain"); dirty != "" {
		fmt.Fprintln(os.Stderr, "note: uncommitted changes stay on your machine; the worker starts from what's pushed.")
	}
	_, b, ok := strings.Cut(up, "/") // origin/feature → feature
	if !ok {
		return up
	}
	return b
}

// askContext builds a redacted resume briefing from the chosen session, or
// the latest indexed session in this repo.
func askContext(top, shortID string) (string, string, error) {
	var session *model.Session
	var err error
	if shortID != "" {
		session, err = store.GetSession(shortID)
		if err != nil {
			return "", "", err
		}
	} else {
		session, err = latestSessionIn(top)
		if err != nil {
			return "", "", err
		}
	}
	messages, err := loadTranscript(session)
	if err != nil {
		return "", "", err
	}
	scrubbed, _ := redact.Redact(messages, redact.Options{Mode: redact.ModeDefault})
	blob := resume.Generate(session, scrubbed)
	const maxContext = 200 * 1024 // the coordinator caps request bodies at 1 MB
	if len(blob) > maxContext {
		blob = blob[:maxContext] + "\n…[context truncated by ses]\n"
	}
	return blob, session.ShortID[:8], nil
}

func latestSessionIn(top string) (*model.Session, error) {
	if top == "" {
		return nil, fmt.Errorf("not in a repo")
	}
	sessions, err := store.ListSessions(db.ListFilter{Project: top, Limit: 50})
	if err != nil {
		return nil, err
	}
	var match []model.Session
	for _, s := range sessions {
		if s.Project == top || s.CWD == top || strings.HasPrefix(s.CWD, top+"/") {
			match = append(match, s)
		}
	}
	if len(match) == 0 {
		return nil, fmt.Errorf("no indexed session in %s (pass --session <id> to pick one)", top)
	}
	sort.Slice(match, func(i, j int) bool { return match[i].StartedAt.After(match[j].StartedAt) })
	return &match[0], nil
}

func firstLine(s string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return truncate(line, n)
}

func init() {
	fleetInitCmd.Flags().StringVar(&initAdminToken, "admin-token", "", "coordinator admin token (default: $FLEET_ADMIN_TOKEN, else asks)")
	fleetInitCmd.Flags().StringVar(&initEmail, "email", "", "your email (default: git config user.email)")
	fleetInviteCmd.Flags().BoolVar(&inviteAdmin, "admin", false, "let them invite others too")
	fleetJoinCmd.Flags().StringVar(&joinName, "name", "", "display name")

	askCmd.Flags().StringVar(&askRepo, "repo", "", "repo to work on (default: this repo's origin)")
	askCmd.Flags().StringVar(&askBranch, "branch", "", "branch to start from (default: your current pushed branch)")
	askCmd.Flags().StringVar(&askSession, "session", "", "session to attach as context (default: your latest in this repo)")
	askCmd.Flags().BoolVar(&askNoContext, "no-context", false, "don't attach session context")
	askCmd.Flags().StringVar(&askTitle, "title", "", "short title (default: start of the request)")
	askCmd.Flags().Int64Var(&askBudget, "budget", 500_000, "token budget for the run (weighted)")
	askCmd.Flags().IntVar(&askTurns, "max-turns", 30, "agent turn limit")
	for _, f := range []string{"budget", "max-turns", "title"} {
		askCmd.Flags().MarkHidden(f)
	}

	fleetCmd.RunE = func(cmd *cobra.Command, args []string) error { return fleetOverview() }
	fleetCmd.AddCommand(fleetInitCmd, fleetInviteCmd, fleetJoinCmd)
	for _, c := range []*cobra.Command{fleetLoginCmd, fleetBoardCmd, fleetEnqueueCmd, fleetTasksCmd} {
		c.Hidden = true
	}
	rootCmd.AddCommand(askCmd)
}
