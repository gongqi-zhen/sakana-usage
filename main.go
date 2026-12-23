package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// version is overridable at build time with -ldflags "-X main.version=...".
// When installed with `go install ...@vX.Y.Z`, the module version is used.
var version = "0.1.0"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			version = v
		}
	}
}

type appConfig struct {
	jsonOut     bool
	noQuota     bool
	noKeychain  bool
	showVersion bool
	pricingPath string
	sakanaHome  string
	tz          string
	baseURL     string
}

func defaultConfig() appConfig {
	home := os.Getenv("SAKANA_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".sakana")
		}
	}
	base := os.Getenv("SAKANA_BASE_URL")
	if base == "" {
		base = "https://api.sakana.ai/v1"
	}
	return appConfig{sakanaHome: home, baseURL: base}
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, out, errOut io.Writer) error {
	cfg := defaultConfig()
	rest, err := parseGlobalArgs(args, &cfg)
	if err != nil {
		return err
	}
	if cfg.showVersion {
		fmt.Fprintf(out, "sakana-usage %s\n", version)
		return nil
	}

	cmd := "summary"
	if len(rest) > 0 {
		switch rest[0] {
		case "help", "--help", "-h":
			fmt.Fprint(out, usageText)
			return nil
		case "summary", "daily", "monthly", "session", "sessions", "quota", "pricing", "doctor":
			cmd = rest[0]
			rest = rest[1:]
		default:
			if !strings.HasPrefix(rest[0], "-") {
				return fmt.Errorf("unknown command %q (try `sakana-usage help`)", rest[0])
			}
		}
	}

	switch cmd {
	case "summary":
		return cmdSummary(&cfg, rest, out, errOut)
	case "daily":
		return cmdDaily(&cfg, rest, out, errOut)
	case "monthly":
		return cmdMonthly(&cfg, rest, out, errOut)
	case "session", "sessions":
		return cmdSession(&cfg, rest, out, errOut)
	case "quota":
		return cmdQuota(&cfg, rest, out, errOut)
	case "pricing":
		return cmdPricing(&cfg, rest, out, errOut)
	case "doctor":
		return cmdDoctor(&cfg, rest, out, errOut)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func parseGlobalArgs(args []string, cfg *appConfig) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			cfg.jsonOut = true
		case arg == "--no-quota":
			cfg.noQuota = true
		case arg == "--no-keychain":
			cfg.noKeychain = true
		case arg == "--version":
			cfg.showVersion = true
		case arg == "--pricing" || strings.HasPrefix(arg, "--pricing="):
			v, next, err := flagValue(args, i, "--pricing")
			if err != nil {
				return nil, err
			}
			cfg.pricingPath, i = v, next
		case arg == "--sakana-home" || strings.HasPrefix(arg, "--sakana-home="):
			v, next, err := flagValue(args, i, "--sakana-home")
			if err != nil {
				return nil, err
			}
			cfg.sakanaHome, i = v, next
		case arg == "--tz" || strings.HasPrefix(arg, "--tz="):
			v, next, err := flagValue(args, i, "--tz")
			if err != nil {
				return nil, err
			}
			cfg.tz, i = v, next
		case arg == "--base-url" || strings.HasPrefix(arg, "--base-url="):
			v, next, err := flagValue(args, i, "--base-url")
			if err != nil {
				return nil, err
			}
			cfg.baseURL, i = v, next
		default:
			rest = append(rest, arg)
		}
	}
	return rest, nil
}

func flagValue(args []string, i int, name string) (string, int, error) {
	arg := args[i]
	if strings.HasPrefix(arg, name+"=") {
		return strings.TrimPrefix(arg, name+"="), i, nil
	}
	if i+1 >= len(args) {
		return "", i, fmt.Errorf("flag %s needs a value", name)
	}
	return args[i+1], i + 1, nil
}

func parseNoFlags(name string, args []string, errOut io.Writer) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected argument %q", name, fs.Arg(0))
	}
	return nil
}

func loadLocation(tz string) (*time.Location, error) {
	if tz == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("load timezone %q: %w", tz, err)
	}
	return loc, nil
}

func timezoneName(loc *time.Location) string {
	if loc != time.Local {
		return loc.String()
	}
	if tz := os.Getenv("TZ"); tz != "" {
		return tz
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(target, "zoneinfo/"); i >= 0 {
			return target[i+len("zoneinfo/"):]
		}
	}
	return loc.String()
}

func parseDateRange(sinceStr, untilStr string, loc *time.Location) (dateFilter, error) {
	var f dateFilter
	if sinceStr != "" {
		t, err := time.ParseInLocation("2006-01-02", sinceStr, loc)
		if err != nil {
			return f, fmt.Errorf("invalid --since %q (expected YYYY-MM-DD)", sinceStr)
		}
		f.since = t
	}
	if untilStr != "" {
		t, err := time.ParseInLocation("2006-01-02", untilStr, loc)
		if err != nil {
			return f, fmt.Errorf("invalid --until %q (expected YYYY-MM-DD)", untilStr)
		}
		f.until = t.AddDate(0, 0, 1)
	}
	if !f.since.IsZero() && !f.until.IsZero() && !f.since.Before(f.until) {
		return f, fmt.Errorf("--since must be on or before --until")
	}
	return f, nil
}

func printWarnings(w io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}

const usageText = `sakana-usage - Sakana Code usage and subscription quota

Usage:
  sakana-usage [global flags] [command] [command flags]

Commands:
  summary   (default) subscription quota and local usage overview
  daily     daily token usage and estimated cost
  monthly   monthly token usage and estimated cost
  session   per-session usage
  quota     subscription quota windows from GET /v1/usage
  pricing   show the loaded pricing table
  doctor    diagnose data sources, pricing, and credentials

Global flags:
  --json                machine-readable JSON output
  --pricing PATH        pricing JSON file (default: ~/.config/sakana-usage/pricing.json or embedded)
  --sakana-home DIR     Sakana data directory (default: $SAKANA_HOME or ~/.sakana)
  --tz ZONE             timezone (default: local time)
  --base-url URL        API base URL (default: $SAKANA_BASE_URL or https://api.sakana.ai/v1)
  --no-quota            skip the quota API request
  --no-keychain         do not read the macOS Keychain for an API key
  --version             print the version

Data sources:
  ~/.sakana/sessions.db and each project's .sakana/sessions/*.jsonl (read-only).
  The sessions.db reader requires the sqlite3 command.
`
