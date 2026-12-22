// Package buildinfo reports which golt build a command binary came from.
//
// Tagged release binaries stamp the version at link time with
// -ldflags "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.6.0".
// A binary installed by "go install ...@version" carries the module version
// in its build metadata instead, so both kinds of install answer -version
// without a separate build step.
package buildinfo

import "runtime/debug"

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
