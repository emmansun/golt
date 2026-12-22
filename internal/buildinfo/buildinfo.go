// Package buildinfo reports which golt build a command binary came from.
//
// Tagged release binaries stamp the version at link time with
// -ldflags "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.6.0".
// A binary installed by "go install ...@version" carries the module version
// in its build metadata instead, so both kinds of install answer -version
// without a separate build step.
package buildinfo

import (
	"runtime/debug"
	"strconv"
	"strings"
)

// Version is the value stamped into release binaries. It stays "dev" for
// local and untagged builds.
var Version = "dev"

// String returns the stamped version, or the build metadata module version
// when no version was stamped, or "dev" when neither is available.
func String() string {
	return pick(Version, mainVersion())
}

// mainVersion reads the main module version recorded in the binary, if any.
func mainVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return info.Main.Version
}

// Requested reports whether args ask for the command version with -version or
// --version. It scans the arguments the way the flag package does, stopping at
// the first positional argument or "--" and skipping the value of a flag named
// in valueFlags, so -out -version is a file name rather than a version query.
// A help flag before the version request keeps its usual help precedence.
// Commands use it to answer -version even when another argument would fail flag
// parsing, such as an unknown flag.
func Requested(args []string, valueFlags ...string) bool {
	takesValue := make(map[string]bool, len(valueFlags))
	for _, name := range valueFlags {
		takesValue[name] = true
	}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--":
			return false
		case arg == "-version" || arg == "--version":
			return true
		case strings.HasPrefix(arg, "-version=") || strings.HasPrefix(arg, "--version="):
			value := arg[strings.IndexByte(arg, '=')+1:]
			if enabled, err := strconv.ParseBool(value); err == nil && enabled {
				return true
			}
			continue
		case arg == "-h" || arg == "--h" || arg == "-help" || arg == "--help":
			return false
		case !strings.HasPrefix(arg, "-") || arg == "-":
			return false
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if strings.Contains(name, "=") {
			continue
		}
		if takesValue[name] && index+1 < len(args) {
			index++
		}
	}
	return false
}

// pick prefers an explicitly stamped version over the module version, but
// treats the placeholders both build paths leave behind as absent.
func pick(stamped, module string) string {
	if stamped != "" && stamped != "dev" && stamped != "(devel)" {
		return stamped
	}
	if module != "" && module != "(devel)" && module != "dev" {
		return module
	}
	return "dev"
}
