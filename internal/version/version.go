// Package version reports the ionchat build version.
package version

import "runtime/debug"

// buildVersion is stamped by release builds via -ldflags.
var buildVersion = "0.1.0"

// String returns the stamped version, or the module version when available.
func String() string {
	if buildVersion != "" && buildVersion != "0.1.0" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	if buildVersion != "" {
		return buildVersion
	}
	return "0.1.0"
}
