package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const forkReleaseAPI = "https://api.github.com/repos/yuanzc188/3x-ui"

var (
	forkTagPattern    = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-fw[0-9]+)?$`)
	fullCommitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

type forkRelease struct {
	Tag    string `json:"tag_name"`
	Draft  bool   `json:"draft"`
	Assets []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"assets"`
}

func findForkUpdate(ctx context.Context) (tag, archive string, current bool, err error) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", false, fmt.Errorf("panel build revision is unavailable")
	}
	var revision string
	for _, entry := range info.Settings {
		switch {
		case entry.Key == "vcs.modified" && entry.Value == "true":
			return "", "", false, fmt.Errorf("panel has an uncommitted build revision")
		case entry.Key == "vcs.revision":
			revision = entry.Value
		}
	}

	arch := runtime.GOARCH
	if arch == "arm" {
		for _, entry := range info.Settings {
			if entry.Key == "GOARM" {
				arch += "v" + strings.SplitN(entry.Value, ",", 2)[0]
				break
			}
		}
	}
	client := (&service.SettingService{}).NewProxiedHTTPClient(8 * time.Second)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return resolveForkUpdate(ctx, client, revision, arch)
}

func resolveForkUpdate(ctx context.Context, client *http.Client, revision, arch string) (tag, archive string, current bool, err error) {
	if !fullCommitPattern.MatchString(revision) {
		return "", "", false, fmt.Errorf("panel build revision is unavailable")
	}
	var releases []forkRelease
	if err := readForkGitHub(ctx, client, "/releases?per_page=30", &releases); err != nil {
		return "", "", false, err
	}
	archive = "x-ui-linux-" + arch + ".tar.gz"
	for _, release := range releases {
		// GitHub returns the newest releases first. Include numbered prereleases
		// and ignore the mutable rolling development tag.
		if release.Draft || !forkTagPattern.MatchString(release.Tag) {
			continue
		}
		tag = release.Tag
		var hasArchive, hasChecksum bool
		for _, asset := range release.Assets {
			if asset.State == "uploaded" {
				hasArchive = hasArchive || asset.Name == archive
				hasChecksum = hasChecksum || asset.Name == archive+".sha256"
			}
		}
		if !hasArchive || !hasChecksum {
			return "", "", false, fmt.Errorf("fork release %s has no complete Linux %s package", tag, arch)
		}
		break
	}
	if tag == "" {
		return "", "", false, fmt.Errorf("no numbered K&K fork release was found")
	}

	var comparison struct {
		Status string `json:"status"`
	}
	if err := readForkGitHub(ctx, client, "/compare/"+revision+"..."+tag+"?per_page=1", &comparison); err != nil {
		return "", "", false, err
	}
	switch comparison.Status {
	case "identical":
		return tag, archive, true, nil
	case "ahead":
		return tag, archive, false, nil
	default:
		return "", "", false, fmt.Errorf("fork release %s does not build on the installed panel revision", tag)
	}
}

func readForkGitHub(ctx context.Context, client *http.Client, path string, obj any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, forkReleaseAPI+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check K&K fork releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("check K&K fork releases: GitHub HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(obj); err != nil {
		return fmt.Errorf("read K&K fork release data: %w", err)
	}
	return nil
}
