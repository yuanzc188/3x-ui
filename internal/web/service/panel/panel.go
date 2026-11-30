package panel

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/global"
	webruntime "github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// PanelService provides business logic for panel management operations.
// It handles panel restart, updates, and system-level panel controls.
type PanelService struct{}

// PanelUpdateInfo describes the numbered fork release available to this installation.
type PanelUpdateInfo struct {
	Channel         string `json:"channel"`
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	CurrentCommit   string `json:"currentCommit,omitempty"`
	LatestCommit    string `json:"latestCommit,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
}

const (
	updateStatePending = "pending"
	updateStateSuccess = "success"
	updateStateFailed  = "failed"
)

// PanelUpdateStatus reports the outcome of the most recently launched panel
// self-update. RunID lets the caller confirm this status belongs to the
// update it started rather than a stale result left over from an earlier
// run; State is one of "pending", "success", or "failed". RunID is a decimal
// string, not a JSON number: it's a formatted UnixNano timestamp, and
// JavaScript's number type can't represent that precisely (it exceeds
// Number.MAX_SAFE_INTEGER), which would let two different runs round to the
// same value on the wire and defeat the whole point of this field.
type PanelUpdateStatus struct {
	RunID      string `json:"runId" example:"1735689600123456789"`
	State      string `json:"state" example:"success"`
	ExitCode   int    `json:"exitCode" example:"0"`
	FinishedAt int64  `json:"finishedAt" example:"1735689612"`
}

// The mutex protects job submission. The script's file lock also prevents
// overlapping runs when the panel restarts and this in-memory slot is lost.
var (
	updateMu      sync.Mutex
	updateRunning bool
	updateStarted time.Time
	updateRunID   int64
	updatePID     int
)

const (
	updateStaleAfter  = 20 * time.Minute
	updateHardCeiling = 2 * time.Hour
)

func (s *PanelService) RestartPanel(delay time.Duration) error {
	go func() {
		time.Sleep(delay)
		if global.TriggerRestart() {
			return
		}
		if runtime.GOOS == "windows" {
			logger.Error("panel restart: no restart hook registered (SIGHUP unsupported on Windows)")
			return
		}
		p, err := os.FindProcess(syscall.Getpid())
		if err != nil {
			logger.Error("panel restart: FindProcess failed:", err)
			return
		}
		if err := p.Signal(syscall.SIGHUP); err != nil {
			logger.Error("failed to send SIGHUP signal:", err)
		}
	}()
	return nil
}

func (s *PanelService) GetUpdateInfo(ctx context.Context) (*PanelUpdateInfo, error) {
	info := &PanelUpdateInfo{Channel: "stable", CurrentVersion: config.GetPanelVersion()}
	if _, _, _, err := forkUpdateTarget(); err != nil {
		return info, nil
	}
	tag, _, current, err := findForkUpdate(ctx)
	if err != nil {
		return nil, err
	}
	info.LatestVersion = tag
	info.UpdateAvailable = !current
	if current {
		info.CurrentVersion = tag
	}
	return info, nil
}

// forkUpdateTarget checks the local installation before offering or launching an update.
func forkUpdateTarget() (exe, bash string, systemd bool, err error) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return "", "", false, fmt.Errorf("panel updates require a Linux installation running as root")
	}
	bash, err = exec.LookPath("bash")
	if err != nil {
		return "", "", false, fmt.Errorf("bash is required to run the panel updater: %w", err)
	}
	exe, err = os.Executable()
	if err != nil {
		return "", "", false, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil || filepath.Base(exe) != "x-ui" {
		return "", "", false, fmt.Errorf("panel updater could not identify the installed x-ui binary")
	}
	manager := "rc-service"
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		manager, systemd = "systemd-run", true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", false, fmt.Errorf("detect service manager: %w", err)
	}
	if _, err := exec.LookPath(manager); err != nil {
		return "", "", false, fmt.Errorf("panel update requires %s: %w", manager, err)
	}
	return exe, bash, systemd, nil
}

// GetUpdateStatus reports the outcome of the most recently launched panel
// self-update, as recorded by the updater's EXIT trap (see the script for why
// that covers every exit path, not just the happy one). This is a best-effort
// side channel: a missing or unreadable status file reads as "pending"
// rather than an error, since the update itself is what matters, not this
// status file.
func (s *PanelService) GetUpdateStatus() *PanelUpdateStatus {
	data, err := os.ReadFile(config.GetUpdateStatusFilePath())
	if err != nil {
		return &PanelUpdateStatus{State: updateStatePending}
	}
	var status PanelUpdateStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return &PanelUpdateStatus{State: updateStatePending}
	}
	if status.State != updateStateSuccess && status.State != updateStateFailed {
		status.State = updateStatePending
	}
	return &status
}

//go:embed fork-update.sh
var forkUpdaterScript string

func (s *PanelService) StartForkUpdate(ctx context.Context) (*webruntime.ForkUpdateLaunch, error) {
	exe, bash, systemd, err := forkUpdateTarget()
	if err != nil {
		return nil, err
	}

	runID := time.Now().UnixNano()
	if !acquireUpdateSlot(runID) {
		return nil, fmt.Errorf("a panel update is already in progress")
	}
	launched := false
	defer func() {
		if !launched {
			releaseUpdateSlot()
		}
	}()

	tag, archive, current, err := findForkUpdate(ctx)
	if err != nil {
		return nil, err
	}
	if current {
		return &webruntime.ForkUpdateLaunch{Tag: tag}, nil
	}
	main := filepath.Dir(exe)
	binDir, err := filepath.Abs(config.GetBinFolderPath())
	if err != nil {
		return nil, err
	}
	statusFile, err := filepath.Abs(config.GetUpdateStatusFilePath())
	if err != nil {
		return nil, err
	}
	var dbPath string
	if config.GetDBKind() == "sqlite" {
		dbPath, err = filepath.EvalSymlinks(config.GetDBPath())
		if err != nil {
			return nil, fmt.Errorf("resolve SQLite database: %w", err)
		}
		dbPath, err = filepath.Abs(dbPath)
		if err != nil {
			return nil, err
		}
	}

	scriptPath, err := writeForkUpdater(filepath.Dir(statusFile))
	if err != nil {
		return nil, err
	}
	defer func() {
		if !launched {
			_ = os.Remove(scriptPath)
		}
	}()

	run := strconv.FormatInt(runID, 10)
	proxy := strings.Replace((&service.SettingService{}).PanelEgressProxyURL(), "socks5://", "socks5h://", 1)
	args := []string{bash, scriptPath, main, binDir, dbPath, statusFile, run, tag, archive, proxy}
	if systemd {
		unitName := "x-ui-fork-update-" + run
		systemdArgs := append([]string{"--unit", unitName, "/usr/bin/env"}, updateProxyEnvVars()...)
		systemdArgs = append(systemdArgs, args...)
		out, err := exec.CommandContext(ctx, "systemd-run", systemdArgs...).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("start fork update job: %w: %s", err, strings.TrimSpace(string(out)))
		}
		logger.Infof("started fork update job via systemd-run unit %s", unitName)
	} else {
		cmd := exec.Command(args[0], args[1:]...)
		setDetachedProcess(cmd)
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start fork update job: %w", err)
		}
		logger.Infof("started fork update job with pid %d", cmd.Process.Pid)
		recordUpdatePID(cmd.Process.Pid)
		go func() { _ = cmd.Wait() }()
	}
	launched = true
	return &webruntime.ForkUpdateLaunch{Tag: tag, RunID: run}, nil
}

func writeForkUpdater(dir string) (string, error) {
	file, err := os.CreateTemp(dir, ".fork-update-*.sh")
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(forkUpdaterScript)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("write panel updater: %w", err)
	}
	return file.Name(), nil
}

// updateProxyEnvVars forwards ambient proxy env vars to systemd-run's child,
// which (unlike the bash fallback) inherits nothing but --setenv.
func updateProxyEnvVars() []string {
	var out []string
	for _, key := range []string{"https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY", "http_proxy", "HTTP_PROXY", "no_proxy", "NO_PROXY"} {
		if v := os.Getenv(key); v != "" {
			out = append(out, key+"="+v)
		}
	}
	return out
}

// acquireUpdateSlot claims the single in-flight-update slot for runID. It
// refuses while another run is genuinely still in flight, but grants the
// slot immediately once that run's own status file reports a terminal
// result (success or failure) -- a fast failure shouldn't force the next
// attempt to wait out updateStaleAfter for no reason. Past updateStaleAfter
// with no terminal status yet, it grants the slot anyway UNLESS the process
// we recorded (updatePID) is confirmed still alive, so a merely-slow run
// isn't mistaken for a crashed one; past updateHardCeiling it grants the
// slot unconditionally regardless of liveness, so a truly wedged run can
// never lock out retries forever.
func acquireUpdateSlot(runID int64) bool {
	updateMu.Lock()
	defer updateMu.Unlock()
	if updateRunning && !previousRunIsTerminal() {
		elapsed := time.Since(updateStarted)
		if elapsed < updateHardCeiling {
			stale := elapsed >= updateStaleAfter
			alive := updatePID > 0 && processAlive(updatePID)
			if !stale || alive {
				return false
			}
		}
	}
	updateRunning = true
	updateStarted = time.Now()
	updateRunID = runID
	updatePID = 0
	return true
}

// recordUpdatePID records the detached process when there is no transient
// systemd service to run the updater.
func recordUpdatePID(pid int) {
	updateMu.Lock()
	updatePID = pid
	updateMu.Unlock()
}

// previousRunIsTerminal reports whether the run currently recorded in
// updateRunID has reached success or failure per its status file. Must be
// called with updateMu held.
func previousRunIsTerminal() bool {
	status := (&PanelService{}).GetUpdateStatus()
	return status.RunID == strconv.FormatInt(updateRunID, 10) && status.State != updateStatePending
}

func releaseUpdateSlot() {
	updateMu.Lock()
	updateRunning = false
	updateMu.Unlock()
}
