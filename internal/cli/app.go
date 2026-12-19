// Package cli implements the agore unified command line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agore-dev/agore/internal/config"
	"github.com/agore-dev/agore/internal/plugin"
	"github.com/agore-dev/agore/internal/version"
	"github.com/spf13/cobra"
)

// App holds the runtime dependencies of the CLI, making it fully testable.
type App struct {
	In            io.Reader
	Out           io.Writer
	Err           io.Writer
	WorkDir       string
	Getenv        func(string) string
	GitHubBaseURL string
	Runner        plugin.Runner
}

// NewApp returns an App wired to the real process streams and environment.
func NewApp() *App {
	return &App{
		In:     os.Stdin,
		Out:    os.Stdout,
		Err:    os.Stderr,
		Getenv: os.Getenv,
		Runner: plugin.DefaultRunner(),
	}
}

// Run executes the CLI with the default App and returns the process exit code.
func Run(args []string) int {
	return NewApp().Run(context.Background(), args)
}

// Run executes the CLI and returns the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if handled, code := a.tryDispatch(ctx, args); handled {
		return code
	}
	root := a.newRootCmd()
	root.SetArgs(args)
	root.SetIn(a.in())
	root.SetOut(a.out())
	root.SetErr(a.err())
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(a.err(), "error:", err)
		return 1
	}
	return 0
}

func (a *App) out() io.Writer {
	if a.Out == nil {
		return io.Discard
	}
	return a.Out
}

func (a *App) err() io.Writer {
	if a.Err == nil {
		return io.Discard
	}
	return a.Err
}

func (a *App) in() io.Reader {
	if a.In == nil {
		return strings.NewReader("")
	}
	return a.In
}

func (a *App) getenv() func(string) string {
	if a.Getenv == nil {
		return os.Getenv
	}
	return a.Getenv
}

func (a *App) runner() plugin.Runner {
	if a.Runner == nil {
		return plugin.DefaultRunner()
	}
	return a.Runner
}

func (a *App) workDir() (string, error) {
	dir := a.WorkDir
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve working directory: %w", err)
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	return abs, nil
}

func (a *App) resolvePath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	wd, err := a.workDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(wd, path), nil
}

func (a *App) githubBaseURL() string {
	if strings.TrimSpace(a.GitHubBaseURL) != "" {
		return a.GitHubBaseURL
	}
	return plugin.DefaultGitHubAPI
}

func (a *App) newManager() (*plugin.Manager, error) {
	dataDir, err := plugin.DataDir(a.getenv())
	if err != nil {
		return nil, err
	}
	client := plugin.NewGitHubClient(a.githubBaseURL(), plugin.TokenFromEnv(a.getenv()))
	return plugin.NewManager(dataDir, client, a.getenv()), nil
}

// loadConfig loads an explicit or discovered config. When no explicit path is
// given and no agore.yaml is discovered, found is false and err is nil.
func (a *App) loadConfig(explicit string) (cfg config.Config, path string, found bool, err error) {
	if strings.TrimSpace(explicit) != "" {
		path, err = a.resolvePath(explicit)
		if err != nil {
			return config.Default(), "", false, err
		}
		cfg, err = config.Load(path)
		if err != nil {
			return config.Default(), path, true, err
		}
		return cfg, path, true, nil
	}
	wd, err := a.workDir()
	if err != nil {
		return config.Default(), "", false, err
	}
	path, err = config.Discover(wd)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			return config.Default(), "", false, nil
		}
		return config.Default(), "", false, err
	}
	cfg, err = config.Load(path)
	if err != nil {
		return config.Default(), path, true, err
	}
	return cfg, path, true, nil
}

// configForAdd returns the path to update for `plugin add`, creating a new
// agore.yaml in the working directory when none exists.
func (a *App) configForAdd(explicit string) (cfg config.Config, path string, err error) {
	cfg, path, found, err := a.loadConfig(explicit)
	if err != nil {
		return config.Default(), "", err
	}
	if found {
		return cfg, path, nil
	}
	if strings.TrimSpace(explicit) != "" {
		path, err = a.resolvePath(explicit)
		if err != nil {
			return config.Default(), "", err
		}
		return config.Default(), path, nil
	}
	wd, err := a.workDir()
	if err != nil {
		return config.Default(), "", err
	}
	return config.Default(), filepath.Join(wd, config.DefaultFileName), nil
}

func parseConfigSpecs(cfg config.Config, path string) (map[string]plugin.Spec, []plugin.Spec, error) {
	m := map[string]plugin.Spec{}
	list := make([]plugin.Spec, 0, len(cfg.Plugins))
	for _, raw := range cfg.Plugins {
		sp, err := plugin.ParseSpec(raw)
		if err != nil {
			location := ""
			if path != "" {
				location = " in " + path
			}
			return nil, nil, fmt.Errorf("invalid plugin %q%s: %w", raw, location, err)
		}
		m[sp.Name] = sp
		list = append(list, sp)
	}
	return m, list, nil
}

func isBuiltinCommand(arg string) bool {
	switch arg {
	case "plugin", "version", "doctor", "completion", "help", "__complete", "__completeNoDesc":
		return true
	default:
		return false
	}
}

// tryDispatch intercepts plugin invocations before Cobra parses any flags, so
// plugin flags (--help, --strict, -o, ...) are forwarded verbatim.
func (a *App) tryDispatch(ctx context.Context, args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	// Forward Cobra completion requests to the plugin binary:
	//   agore __complete <plugin> <words...>
	// becomes
	//   agore-<plugin> __complete <words...>
	if args[0] == "__complete" || args[0] == "__completeNoDesc" {
		if len(args) >= 2 && !strings.HasPrefix(args[1], "-") && !isBuiltinCommand(args[1]) {
			name := args[1]
			res, err := a.resolvePlugin(name, "")
			if err == nil {
				pluginArgs := append([]string{args[0]}, args[2:]...)
				return true, a.runResolved(ctx, res, pluginArgs)
			}
		}
		return false, 0
	}
	configPath := ""
	idx := 0
	for idx < len(args) {
		arg := args[idx]
		if arg == "--config" && idx+1 < len(args) {
			configPath = args[idx+1]
			idx += 2
			continue
		}
		if strings.HasPrefix(arg, "--config=") {
			configPath = strings.TrimPrefix(arg, "--config=")
			idx++
			continue
		}
		break
	}
	if idx >= len(args) {
		return false, 0
	}
	first := args[idx]
	if strings.HasPrefix(first, "-") || isBuiltinCommand(first) {
		return false, 0
	}
	return true, a.dispatchPlugin(ctx, first, args[idx+1:], configPath)
}

func (a *App) resolvePlugin(name, configPath string) (plugin.Resolved, error) {
	if err := plugin.ValidatePluginName(name); err != nil {
		return plugin.Resolved{}, err
	}
	mgr, err := a.newManager()
	if err != nil {
		return plugin.Resolved{}, err
	}
	cfg, path, found, err := a.loadConfig(configPath)
	if err != nil {
		return plugin.Resolved{}, err
	}
	var configSpec *plugin.Spec
	if found {
		specs, _, err := parseConfigSpecs(cfg, path)
		if err != nil {
			return plugin.Resolved{}, err
		}
		if sp, ok := specs[name]; ok {
			spCopy := sp
			configSpec = &spCopy
		}
	}
	return mgr.ResolveCommand(name, configSpec)
}

func (a *App) dispatchPlugin(ctx context.Context, name string, pluginArgs []string, configPath string) int {
	res, err := a.resolvePlugin(name, configPath)
	if err != nil {
		_, _ = fmt.Fprintln(a.err(), "error:", err)
		return 1
	}
	return a.runResolved(ctx, res, pluginArgs)
}

func (a *App) runResolved(ctx context.Context, res plugin.Resolved, pluginArgs []string) int {
	code, err := a.runner().Run(ctx, res.Path, pluginArgs, a.in(), a.out(), a.err(), os.Environ())
	if err != nil {
		_, _ = fmt.Fprintln(a.err(), "error:", err)
		if code == 0 {
			return 1
		}
		return code
	}
	if code < 0 {
		return 1
	}
	return code
}

func (a *App) newRootCmd() *cobra.Command {
	var configPath string
	root := &cobra.Command{
		Use:   "agore",
		Short: "Unified CLI and plugin manager for the Agore toolchain",
		Long: "agore is the unified CLI for the Agore toolchain. It manages the unified agore.yaml\n" +
			"configuration, installs and links plugins (agore-skill, agore-eval and third-party\n" +
			"agore-* plugins) with verified releases, and dispatches `agore <plugin> [args...]`\n" +
			"directly to the plugin binary.",
		Version:       version.BuildVersion,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetVersionTemplate("agore {{.Version}}\n")
	root.PersistentFlags().StringVar(&configPath, "config", "", "path to agore.yaml (default: discovered upward from current directory)")
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(
		a.newPluginCmd(&configPath),
		a.newVersionCmd(),
		a.newDoctorCmd(&configPath),
		a.newCompletionCmd(),
	)
	return root
}
