package hostload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/pluginsdk"
)

const (
	hostEnv       = "CLUBMATE_AGENTS_SLOT_HOST"
	cpuWindow     = 10 * time.Second
	SimsCacheFor  = 5 * time.Second
	SimsIdleFor   = 30 * time.Second
	simsWaitDelay = time.Second
	agentSimStart = "cm-"
	gigabyte      = 1 << 30
)

var simsTimeout = 10 * time.Second

type SimDevice struct {
	Name string `json:"name"`
	UDID string `json:"udid"`
}

type Load interface {
	CPU() float64
	MemFreeGB() float64
	BootedSims() []SimDevice
}

type tickSample struct {
	at    time.Time
	ticks proc.HostTicks
}

type Machine struct {
	mu      sync.Mutex
	samples []tickSample
	sims    []SimDevice
	simsAt  time.Time

	refreshing bool
}

func New() Load {
	if path := os.Getenv(hostEnv); path != "" {
		return fileLoad(path)
	}
	return &Machine{}
}

func (m *Machine) Sample(now time.Time) {
	t, err := proc.HostCPUTicks()
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples = append(m.samples, tickSample{at: now, ticks: t})
	for len(m.samples) > 2 && now.Sub(m.samples[1].at) >= cpuWindow {
		m.samples = m.samples[1:]
	}
}

func (m *Machine) CPU() float64 {
	m.Sample(time.Now())
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.samples) < 2 {
		return 0
	}
	first, last := m.samples[0].ticks, m.samples[len(m.samples)-1].ticks
	if last.Total <= first.Total {
		return 0
	}
	return float64(last.Busy-first.Busy) / float64(last.Total-first.Total) * 100
}

func (m *Machine) MemFreeGB() float64 {
	free, err := proc.HostMemFree()
	if err != nil {
		return 0
	}
	return float64(free) / gigabyte
}

func (m *Machine) BootedSims() []SimDevice {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sims
}

func (m *Machine) RefreshSims(now time.Time, maxAge time.Duration) {
	m.mu.Lock()
	if m.refreshing || now.Sub(m.simsAt) < maxAge {
		m.mu.Unlock()
		return
	}
	m.refreshing = true
	m.mu.Unlock()
	sims := bootedSims()
	m.mu.Lock()
	m.sims, m.simsAt, m.refreshing = sims, now, false
	m.mu.Unlock()
}

func bootedSims() []SimDevice {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("list the simulators"), simsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "list", "devices", "booted", "-j")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = simsWaitDelay
	out, err := cmd.Output()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	var list struct {
		Devices map[string][]struct {
			SimDevice
			State string `json:"state"`
		} `json:"devices"`
	}
	if json.Unmarshal(out, &list) != nil {
		return nil
	}
	var sims []SimDevice
	for _, devices := range list.Devices {
		for _, d := range devices {
			if d.State == "Booted" {
				sims = append(sims, d.SimDevice)
			}
		}
	}
	return sims
}

func AgentSims(sims []SimDevice) []string {
	var names []string
	for _, s := range sims {
		if strings.HasPrefix(s.Name, agentSimStart) {
			names = append(names, s.Name)
		}
	}
	return names
}

type fileLoad string

type fileLoadData struct {
	CPU       float64     `json:"cpu"`
	MemFreeGB float64     `json:"memFreeGB"`
	Sims      []SimDevice `json:"sims"`
}

func (f fileLoad) read() fileLoadData {
	var d fileLoadData
	if raw, err := os.ReadFile(string(f)); err == nil {
		_ = json.Unmarshal(raw, &d)
	}
	return d
}

func (f fileLoad) CPU() float64 { return f.read().CPU }

func (f fileLoad) MemFreeGB() float64 { return f.read().MemFreeGB }

func (f fileLoad) BootedSims() []SimDevice { return f.read().Sims }
