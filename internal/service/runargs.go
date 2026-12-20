package service

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// KeeperFromArgs builds a keeper from `service run` arguments.
func KeeperFromArgs(args []string, log io.Writer) (*Keeper, error) {
	return keeperFromArgs(args, log)
}

func keeperFromArgs(args []string, log io.Writer) (*Keeper, error) {
	// Accept either the full CLI argv tail or just the flags after "service run".
	if len(args) >= 2 && args[0] == "service" && args[1] == "run" {
		args = args[2:]
	} else if len(args) >= 1 && args[0] == "run" {
		args = args[1:]
	}

	k := &Keeper{
		Refresh: DefaultRefresh,
		Timeout: 3 * time.Second,
		Log:     log,
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := splitFlag(arg)
		switch name {
		case "-c", "--config":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			k.ConfigPath = v
			i = next
		case "-i", "--interface":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			k.Interface = v
			i = next
		case "--location":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			k.Location = v
			i = next
		case "--search-addr":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			k.SearchAddr = v
			i = next
		case "--timeout":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			d, err := parseDuration(v)
			if err != nil {
				return nil, err
			}
			k.Timeout = d
			i = next
		case "--refresh":
			v, next, err := flagValue(args, i, value, hasValue, name)
			if err != nil {
				return nil, err
			}
			d, err := parseDuration(v)
			if err != nil {
				return nil, err
			}
			k.Refresh = d
			i = next
		case "-v", "--verbose":
			// accepted for compatibility; keeper always logs to the provided writer
		default:
			if strings.HasPrefix(arg, "-") {
				return nil, fmt.Errorf("unknown flag %s", arg)
			}
			return nil, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	if strings.TrimSpace(k.ConfigPath) == "" {
		k.ConfigPath = "igdmap.toml"
	}
	if k.Refresh < MinRefresh {
		return nil, fmt.Errorf("refresh interval %s is shorter than %s", k.Refresh, MinRefresh)
	}
	return k, nil
}

func splitFlag(arg string) (name, value string, hasValue bool) {
	if strings.HasPrefix(arg, "--") {
		if key, val, ok := strings.Cut(arg, "="); ok {
			return key, val, true
		}
		return arg, "", false
	}
	if len(arg) > 2 && arg[1] != '-' {
		return arg[:2], arg[2:], true
	}
	return arg, "", false
}

func flagValue(args []string, i int, value string, hasValue bool, name string) (string, int, error) {
	if hasValue {
		if value == "" {
			return "", i, fmt.Errorf("%s requires a value", name)
		}
		return value, i, nil
	}
	if i+1 >= len(args) {
		return "", i, fmt.Errorf("%s requires a value", name)
	}
	return args[i+1], i + 1, nil
}

func parseDuration(v string) (time.Duration, error) {
	d, err := time.ParseDuration(v)
	if err == nil {
		return d, nil
	}
	if secs, convErr := strconv.Atoi(v); convErr == nil {
		return time.Duration(secs) * time.Second, nil
	}
	return 0, fmt.Errorf("invalid duration %q", v)
}
