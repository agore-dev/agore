package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/agore-dev/agore/internal/config"
	"github.com/agore-dev/agore/internal/plugin"
	"github.com/agore-dev/agore/internal/version"
	"github.com/spf13/cobra"
)

func (a *App) newPluginCmd(configPath *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin",
		Short: "Install, sync, update, link and inspect plugins",
		Long:  "Manage agore-* plugins: install verified GitHub releases, sync or update agore.yaml declarations, link local development binaries, and list discovered plugins.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		a.newPluginInstallCmd(),
		a.newPluginAddCmd(configPath),
		a.newPluginSyncCmd(configPath),
		a.newPluginUpdateCmd(configPath),
		a.newPluginRemoveCmd(configPath),
		a.newPluginListCmd(configPath),
		a.newPluginLinkCmd(),
		a.newPluginUnlinkCmd(),
	)
	return cmd
}

func (a *App) newPluginInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install <spec...>",
		Short: "Install one or more plugins from verified GitHub releases",
		Long: "Install one or more plugins. Specs are official short names (skill, eval),\n" +
			"versioned constraints (skill@0.4, skill@0.4.2, eval@v0.2) or third-party\n" +
			"owner/repo specs (owner/agore-foo@1).",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			specs, err := parseSpecArgs(args)
			if err != nil {
				return err
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			for _, sp := range specs {
				res, err := mgr.Install(cmd.Context(), sp, false)
				if err != nil {
					return err
				}
				printInstallResult(a.out(), res)
			}
			return nil
		},
	}
}

func (a *App) newPluginAddCmd(configPath *string) *cobra.Command {
	var pin bool
	cmd := &cobra.Command{
		Use:   "add <spec...>",
		Short: "Install plugins and record them in agore.yaml",
		Long: "Install one or more plugins and add them to the plugins: list in agore.yaml,\n" +
			"preserving all other sections and comments. Use --pin to write the exact\n" +
			"resolved version (without a leading v).",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			specs, err := parseSpecArgs(args)
			if err != nil {
				return err
			}
			cfg, path, err := a.configForAdd(*configPath)
			if err != nil {
				return err
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			entries := append([]string{}, cfg.Plugins...)
			var added []string
			for _, sp := range specs {
				res, err := mgr.Install(cmd.Context(), sp, false)
				if err != nil {
					return err
				}
				printInstallResult(a.out(), res)
				entrySpec := sp
				if pin {
					v, err := version.ParseVersion(res.Version)
					if err != nil {
						return fmt.Errorf("pin resolved version %q: %w", res.Version, err)
					}
					entrySpec = sp.WithExactVersion(v)
				}
				entry := entrySpec.String()
				entries = upsertPluginEntry(entries, sp.Name, entry)
				added = append(added, entry)
			}
			if err := config.SavePlugins(path, entries); err != nil {
				return err
			}
			for _, entry := range added {
				_, _ = fmt.Fprintf(a.out(), "added %s to %s\n", entry, path)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&pin, "pin", false, "write the exact resolved version (without v) to agore.yaml")
	return cmd
}

func (a *App) newPluginSyncCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Install all plugins declared in agore.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, path, found, err := a.loadConfig(*configPath)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("no agore.yaml found; run `agore plugin add <spec>` to create one")
			}
			_, specs, err := parseConfigSpecs(cfg, path)
			if err != nil {
				return err
			}
			if len(specs) == 0 {
				_, _ = fmt.Fprintf(a.out(), "no plugins declared in %s\n", path)
				return nil
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			failures := 0
			for _, sp := range specs {
				res, err := mgr.Install(cmd.Context(), sp, false)
				if err != nil {
					failures++
					_, _ = fmt.Fprintf(a.err(), "error: %s: %v\n", sp.String(), err)
					continue
				}
				printInstallResult(a.out(), res)
			}
			if failures > 0 {
				return fmt.Errorf("%d plugin(s) failed to sync", failures)
			}
			return nil
		},
	}
}

func (a *App) newPluginUpdateCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "update [name...]",
		Short: "Update installed plugins to the latest matching release",
		Long: "Update named plugins, or all installed managed plugins when no names are given.\n" +
			"Plugins declared in agore.yaml update within their declared constraint; others\n" +
			"update to the latest stable release.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, path, found, err := a.loadConfig(*configPath)
			if err != nil {
				return err
			}
			cfgSpecs := map[string]plugin.Spec{}
			if found {
				cfgSpecs, _, err = parseConfigSpecs(cfg, path)
				if err != nil {
					return err
				}
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			var names []string
			if len(args) > 0 {
				names = args
				for _, name := range names {
					if err := plugin.ValidatePluginName(name); err != nil {
						return err
					}
				}
			} else {
				managed, err := mgr.Store.ListManaged()
				if err != nil {
					return err
				}
				if len(managed) == 0 {
					_, _ = fmt.Fprintln(a.out(), "no plugins installed")
					return nil
				}
				for _, mp := range managed {
					names = append(names, mp.Name)
				}
			}
			sort.Strings(names)
			for _, name := range names {
				sp, err := specForName(mgr, cfgSpecs, name)
				if err != nil {
					return err
				}
				res, err := mgr.Update(cmd.Context(), sp)
				if err != nil {
					return err
				}
				switch {
				case !res.Changed:
					_, _ = fmt.Fprintf(a.out(), "up to date %s %s\n", res.Name, res.To)
				case res.From != "":
					_, _ = fmt.Fprintf(a.out(), "updated %s %s -> %s\n", res.Name, res.From, res.To)
				default:
					_, _ = fmt.Fprintf(a.out(), "updated %s -> %s\n", res.Name, res.To)
				}
			}
			return nil
		},
	}
}

func specForName(mgr *plugin.Manager, cfgSpecs map[string]plugin.Spec, name string) (plugin.Spec, error) {
	if sp, ok := cfgSpecs[name]; ok {
		return sp, nil
	}
	if md, err := mgr.Store.LatestMetadata(name); err == nil && md.Owner != "" && md.Repo != "" {
		sp := plugin.Spec{
			Name:       name,
			Owner:      md.Owner,
			Repo:       md.Repo,
			Binary:     md.Binary,
			Constraint: version.Constraint{Kind: version.ConstraintLatest},
		}
		if entry, ok := plugin.Official[name]; ok && strings.EqualFold(entry.Owner, md.Owner) && strings.EqualFold(entry.Repo, md.Repo) {
			sp.Official = true
			sp.Owner = entry.Owner
			sp.Repo = entry.Repo
			sp.Binary = entry.Binary
		}
		return sp, nil
	}
	if entry, ok := plugin.Official[name]; ok {
		return plugin.Spec{
			Name:       entry.Name,
			Owner:      entry.Owner,
			Repo:       entry.Repo,
			Binary:     entry.Binary,
			Constraint: version.Constraint{Kind: version.ConstraintLatest},
			Official:   true,
		}, nil
	}
	return plugin.Spec{}, fmt.Errorf("cannot determine source repository for plugin %s; declare it in agore.yaml or install it first", name)
}

func (a *App) newPluginRemoveCmd(configPath *string) *cobra.Command {
	var fromConfig bool
	cmd := &cobra.Command{
		Use:   "remove <name...>",
		Short: "Uninstall managed plugins and remove them from agore.yaml",
		Long: "Remove managed plugin versions and linked registrations. When agore.yaml is\n" +
			"found, matching entries are removed from its plugins list as well. With\n" +
			"--from-config, remove every plugin declared in agore.yaml.",
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			if !fromConfig && len(args) == 0 {
				return fmt.Errorf("at least one plugin name is required (or use --from-config)")
			}
			cfg, path, found, err := a.loadConfig(*configPath)
			if err != nil {
				return err
			}
			var names []string
			var entries []string
			if found {
				entries = append([]string{}, cfg.Plugins...)
			}
			if fromConfig {
				if !found {
					return fmt.Errorf("no agore.yaml found")
				}
				_, specs, err := parseConfigSpecs(cfg, path)
				if err != nil {
					return err
				}
				for _, sp := range specs {
					names = append(names, sp.Name)
				}
				if len(names) == 0 {
					_, _ = fmt.Fprintf(a.out(), "no plugins declared in %s\n", path)
					return nil
				}
			} else {
				names = append(names, args...)
				for _, name := range names {
					if err := plugin.ValidatePluginName(name); err != nil {
						return err
					}
				}
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			sort.Strings(names)
			for _, name := range names {
				res, err := mgr.Remove(name)
				if err != nil {
					return err
				}
				if !res.Removed && !res.WasLinked {
					if fromConfig {
						_, _ = fmt.Fprintf(a.out(), "not installed %s\n", name)
						continue
					}
					return fmt.Errorf("plugin %s is not installed", name)
				}
				if len(res.Versions) > 0 {
					_, _ = fmt.Fprintf(a.out(), "removed %s %s\n", name, strings.Join(res.Versions, ", "))
				} else {
					_, _ = fmt.Fprintf(a.out(), "removed %s\n", name)
				}
			}
			if found {
				updated := entries
				changed := false
				for _, name := range names {
					var removed bool
					updated, removed = removePluginEntry(updated, name)
					if removed {
						changed = true
					}
				}
				if changed {
					if err := config.SavePlugins(path, updated); err != nil {
						return err
					}
					_, _ = fmt.Fprintf(a.out(), "updated %s\n", path)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&fromConfig, "from-config", false, "remove all plugins declared in agore.yaml")
	return cmd
}

func (a *App) newPluginListCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List installed, linked, PATH and agore.yaml plugins",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			cfg, path, found, err := a.loadConfig(*configPath)
			if err != nil {
				return err
			}
			out := a.out()

			managed, err := mgr.Store.ListManaged()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "Installed plugins:")
			if len(managed) == 0 {
				_, _ = fmt.Fprintln(out, "  (none)")
			}
			for _, mp := range managed {
				versions := make([]string, 0, len(mp.Versions))
				for _, iv := range mp.Versions {
					versions = append(versions, iv.Version.String())
				}
				current := mp.Current
				if current == "" {
					current = versions[0]
				}
				_, _ = fmt.Fprintf(out, "  %s %s (current: %s)\n", mp.Name, strings.Join(versions, ", "), current)
			}

			links, err := mgr.Store.LoadLinks()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "Linked plugins:")
			if len(links) == 0 {
				_, _ = fmt.Fprintln(out, "  (none)")
			}
			linkNames := make([]string, 0, len(links))
			for name := range links {
				linkNames = append(linkNames, name)
			}
			sort.Strings(linkNames)
			for _, name := range linkNames {
				_, _ = fmt.Fprintf(out, "  %s -> %s\n", name, links[name])
			}

			pathPlugins := plugin.ScanPath(a.getenv())
			_, _ = fmt.Fprintln(out, "PATH plugins:")
			if len(pathPlugins) == 0 {
				_, _ = fmt.Fprintln(out, "  (none)")
			}
			for _, name := range plugin.SortedPathNames(pathPlugins) {
				_, _ = fmt.Fprintf(out, "  %s -> %s\n", name, pathPlugins[name])
			}

			if !found {
				_, _ = fmt.Fprintln(out, "Config: (none)")
				return nil
			}
			_, _ = fmt.Fprintf(out, "Config: %s\n", path)
			if len(cfg.Plugins) == 0 {
				_, _ = fmt.Fprintln(out, "  plugins: (none)")
			} else {
				_, _ = fmt.Fprintln(out, "  plugins:")
				for _, entry := range cfg.Plugins {
					_, _ = fmt.Fprintf(out, "    - %s\n", entry)
				}
			}
			return nil
		},
	}
}

func (a *App) newPluginLinkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "link <binary-path>",
		Short: "Link a local plugin binary for development",
		Long: "Register a local agore-<name> binary as the highest-priority source for\n" +
			"`agore <name>`. No custom environment variables are needed.",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			binaryPath, err := a.resolvePath(args[0])
			if err != nil {
				return err
			}
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			res, err := mgr.Link(binaryPath)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(a.out(), "linked %s -> %s\n", res.Name, res.Path)
			return nil
		},
	}
}

func (a *App) newPluginUnlinkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unlink <name>",
		Short: "Remove a linked local plugin",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			mgr, err := a.newManager()
			if err != nil {
				return err
			}
			if _, err := mgr.Unlink(args[0]); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(a.out(), "unlinked %s\n", args[0])
			return nil
		},
	}
}

func parseSpecArgs(args []string) ([]plugin.Spec, error) {
	specs := make([]plugin.Spec, 0, len(args))
	for _, raw := range args {
		sp, err := plugin.ParseSpec(raw)
		if err != nil {
			return nil, err
		}
		specs = append(specs, sp)
	}
	return specs, nil
}

func printInstallResult(w io.Writer, res plugin.InstallResult) {
	if res.AlreadyInstalled {
		_, _ = fmt.Fprintf(w, "already installed %s %s\n", res.Name, res.Version)
		return
	}
	_, _ = fmt.Fprintf(w, "installed %s %s\n", res.Name, res.Version)
}

func upsertPluginEntry(entries []string, name, replacement string) []string {
	out := make([]string, 0, len(entries)+1)
	replaced := false
	for _, raw := range entries {
		sp, err := plugin.ParseSpec(raw)
		if err == nil && sp.Name == name {
			if !replaced {
				out = append(out, replacement)
				replaced = true
			}
			continue
		}
		out = append(out, raw)
	}
	if !replaced {
		out = append(out, replacement)
	}
	return out
}

func removePluginEntry(entries []string, name string) ([]string, bool) {
	out := make([]string, 0, len(entries))
	removed := false
	for _, raw := range entries {
		sp, err := plugin.ParseSpec(raw)
		if err == nil && sp.Name == name {
			removed = true
			continue
		}
		out = append(out, raw)
	}
	return out, removed
}
