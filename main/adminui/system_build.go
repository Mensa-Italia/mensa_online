package adminui

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

type sysBuildInfo struct {
	PocketBase string `json:"pocketbase"`
	Go         string `json:"go"`
	Module     string `json:"module"`
	// Commit e CommitTime vengono dal VCS stampato da go build (vuoti se
	// il binario e` stato compilato fuori da un checkout git o con
	// -buildvcs=false); Dirty dice se c'erano modifiche non committate.
	Commit     string `json:"commit,omitempty"`
	CommitTime string `json:"commit_time,omitempty"`
	Dirty      bool   `json:"dirty,omitempty"`
	OS         string `json:"os"`
	Started    string `json:"started"`
	UptimeSec  int64  `json:"uptime_seconds"`
	Hostname   string `json:"hostname,omitempty"`
	Dev        bool   `json:"dev,omitempty"`
}

func sysReadBuildInfo(app core.App, now time.Time) sysBuildInfo {
	b := sysBuildInfo{
		Go:        runtime.Version(),
		OS:        runtime.GOOS + "/" + runtime.GOARCH,
		Started:   sysDtString(sysProcessStart),
		UptimeSec: int64(now.Sub(sysProcessStart).Seconds()),
		Dev:       app.IsDev(),
	}
	if h, err := os.Hostname(); err == nil {
		b.Hostname = h
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return b
	}
	b.Module = info.Main.Path
	for _, dep := range info.Deps {
		if dep.Path == "github.com/pocketbase/pocketbase" {
			b.PocketBase = strings.TrimPrefix(dep.Version, "v")
			if dep.Replace != nil {
				b.PocketBase += " (replace " + dep.Replace.Path + ")"
			}
		}
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Commit = s.Value
		case "vcs.time":
			b.CommitTime = s.Value
		case "vcs.modified":
			b.Dirty = s.Value == "true"
		}
	}
	return b
}
