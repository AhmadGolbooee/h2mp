package version

import (
	"fmt"
	"runtime"
)

// Build metadata variables are overridden at build time with -ldflags -X.
var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
	Dirty   = "unknown"
)

// Info is the deterministic build metadata exposed by the CLI.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	Date      string `json:"date"`
	Dirty     string `json:"dirty"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// Build returns the current binary build metadata.
func Build() Info {
	return Info{
		Version:   Version,
		Commit:    Commit,
		Date:      Date,
		Dirty:     Dirty,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

// String returns a stable human-readable summary of build metadata.
func (i Info) String() string {
	return fmt.Sprintf(
		"h2mp version %s (commit %s, date %s, dirty %s, %s, %s/%s)",
		i.Version, i.Commit, i.Date, i.Dirty, i.GoVersion, i.OS, i.Arch,
	)
}
