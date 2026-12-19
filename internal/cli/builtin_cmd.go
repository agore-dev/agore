package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agore-dev/agore/internal/config"
	"github.com/agore-dev/agore/internal/plugin"
	"github.com/agore-dev/agore/internal/version"
	"github.com/spf13/cobra"
)

func (a *App) newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print agore version and all discovered plugins",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := a.out()
			_, _ = fmt.Fprintf(out, "agore %s (commit %s, built %s)\n", version.BuildVersion, version.Commit, version.Date)
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			discovered, err := mgr.DiscoverPlugins(cmd.Context())
			if err != nil {
				return err
			}
			if len(discovered) == 0 {
				_, _ = fmt.Fprintln(out, "plugins: none")
				return nil
			}
			_, _ = fmt.Fprintln(out, "plugins:")
			for _, p := range discovered {
				_, _ = fmt.Fprintf(out, "  %s %s (%s) %s\n", p.Name, p.Version, p.Source, p.Path)
			}
			return nil
		},
	}
}

func (a *App) newDoctorCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Verify configuration, plugin directory, discovered plugins and GitHub token",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			type check struct {
				name   string
				status string
				detail string
			}
			var checks []check
			add := func(name, status, detail string) {
				checks = append(checks, check{name: name, status: status, detail: detail})
			}

			// 1. Config discovery and validity.
			cfgLoaded := false
			var cfg config.Config
			var cfgFile string
			if strings.TrimSpace(*configPath) != "" {
				path, err := a.resolvePath(*configPath)
				if err != nil {
					add("config", "fail", err.Error())
				} else if !config.Exists(path) {
					add("config", "fail", "not found: "+path)
				} else if loaded, err := config.Load(path); err != nil {
					add("config", "fail", err.Error())
				} else {
					cfg, cfgFile, cfgLoaded = loaded, path, true
				}
			} else if wd, err := a.workDir(); err != nil {
				add("config", "fail", err.Error())
			} else if path, err := config.Discover(wd); err != nil {
				if errors.Is(err, config.ErrNotFound) {
					add("config", "warn", "no agore.yaml found from "+wd+" (optional)")
				} else {
					add("config", "fail", err.Error())
				}
			} else if loaded, err := config.Load(path); err != nil {
				add("config", "fail", err.Error())
			} else {
				cfg, cfgFile, cfgLoaded = loaded, path, true
			}
			if cfgLoaded {
				if _, specs, err := parseConfigSpecs(cfg, cfgFile); err != nil {
					add("config", "fail", err.Error())
				} else {
					add("config", "ok", fmt.Sprintf("%s (%d plugin(s) declared)", cfgFile, len(specs)))
				}
			}

			// 2. Plugin directory.
			dataDir, err := plugin.DataDir(a.getenv())
			if err != nil {
				add("plugin-directory", "fail", err.Error())
			} else {
				root := filepath.Join(dataDir, "plugins")
				if err := os.MkdirAll(root, 0o755); err != nil {
					add("plugin-directory", "fail", err.Error())
				} else {
					add("plugin-directory", "ok", root)
				}
			}

			// 3. Discovered plugins.
			mgr, err := a.newManager()
			if err != nil {
				add("plugins", "fail", err.Error())
			} else {
				links, linksErr := mgr.Store.LoadLinks()
				managed, managedErr := mgr.Store.ListManaged()
				switch {
				case linksErr != nil:
					add("plugins", "fail", linksErr.Error())
				case managedErr != nil:
					add("plugins", "fail", managedErr.Error())
				default:
					pathPlugins := plugin.ScanPath(a.getenv())
					add("plugins", "ok", fmt.Sprintf("managed=%d linked=%d path=%d", len(managed), len(links), len(pathPlugins)))
				}
			}

			// 4. GitHub token presence (never print the value).
			switch {
			case strings.TrimSpace(a.getenv()("GITHUB_TOKEN")) != "":
				add("github-token", "ok", "GITHUB_TOKEN is set")
			case strings.TrimSpace(a.getenv()("GH_TOKEN")) != "":
				add("github-token", "ok", "GH_TOKEN is set")
			default:
				add("github-token", "warn", "GITHUB_TOKEN is not set (set GITHUB_TOKEN or GH_TOKEN to avoid public rate limits)")
			}

			failures := 0
			for _, c := range checks {
				_, _ = fmt.Fprintf(a.out(), "[%s] %s: %s\n", c.status, c.name, c.detail)
				if c.status == "fail" {
					failures++
				}
			}
			if failures > 0 {
				return fmt.Errorf("doctor found %d failed check(s)", failures)
			}
			return nil
		},
	}
}

func (a *App) newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Generate shell completion scripts",
		Long: "Generate a completion script for bash, zsh, fish or powershell. With no\n" +
			"argument, the shell is detected from $SHELL when possible.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shell := ""
			if len(args) == 1 {
				shell = strings.ToLower(strings.TrimSpace(args[0]))
			} else {
				detected := filepath.Base(strings.TrimSpace(a.getenv()("SHELL")))
				shell = strings.ToLower(detected)
			}
			root := cmd.Root()
			switch shell {
			case "bash":
				return root.GenBashCompletion(a.out())
			case "zsh":
				return root.GenZshCompletion(a.out())
			case "fish":
				return root.GenFishCompletion(a.out(), true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(a.out())
			default:
				return fmt.Errorf("unsupported shell %q (choose bash, zsh, fish or powershell)", shell)
			}
		},
	}
}
