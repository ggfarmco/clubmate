package resources

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	CountProcesses  = "processes"
	CountSimulators = "simulators"
	KindTest        = "test"
	KindSim         = "sim"

	DefaultCPU    = 80
	DefaultSettle = 20 * time.Second

	maxWait      = 8 * time.Minute
	waitMin      = time.Minute
	waitMax      = time.Hour
	simMem       = 4
	simMax       = 2
	coresPerTest = 6
)

var (
	ErrKind     = errors.New("a kind needs an id of lowercase letters, digits or -, unique")
	errMax      = errors.New("max is 1 or more")
	errCPU      = errors.New("cpu is from 0 to 100 (0: no check)")
	errNegative = errors.New("memory floor and settle pause are 0 or more")
	errCount    = errors.New("count is processes or simulators")
	errPattern  = errors.New("a pattern is not a valid regular expression")
	errWait     = errors.New("max wait is from 1 to 60 minutes")

	idPattern    = regexp.MustCompile(`^[a-z0-9-]+$`)
	testPatterns = []string{`\bmake\s+(test|test-stress|lint-tests)\b`, `\bgo\s+test\b`, `\bxcodebuild\b.*\btest\b`, `\bswift\s+test\b`, `\bcargo\s+(test|nextest)\b`}
	simPatterns  = []string{`\bsim\.sh\s+up\b`, `\bsimctl\s+boot\b`, `\bmake\s+companion-ui-test\b`}
	countKinds   = []string{CountProcesses, CountSimulators}
)

type Seconds time.Duration

func (s Seconds) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(s).Seconds())
}

func (s *Seconds) UnmarshalJSON(raw []byte) error {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return err
	}
	*s = Seconds(f * float64(time.Second))
	return nil
}

type Kind struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Max       int      `json:"max"`
	CPU       float64  `json:"cpu"`
	MemFreeGB float64  `json:"memFreeGB"`
	Settle    Seconds  `json:"settle"`
	Count     string   `json:"count"`
	Patterns  []string `json:"patterns"`
}

type Config struct {
	Enabled bool    `json:"enabled"`
	MaxWait Seconds `json:"maxWait"`
	Kinds   []Kind  `json:"kinds"`
}

func DefaultKinds(cores int) []Kind {
	return []Kind{
		{ID: KindSim, Label: "Simulators", Max: simMax, CPU: DefaultCPU, MemFreeGB: simMem, Settle: Seconds(DefaultSettle), Count: CountSimulators, Patterns: slices.Clone(simPatterns)},
		{ID: KindTest, Label: "Tests", Max: max(1, cores/coresPerTest), CPU: DefaultCPU, Settle: Seconds(DefaultSettle), Count: CountProcesses, Patterns: slices.Clone(testPatterns)},
	}
}

func defaultConfig(cores int) Config {
	return Config{Enabled: true, MaxWait: Seconds(maxWait), Kinds: DefaultKinds(cores)}
}

func (c Config) Clone() Config {
	c.Kinds = slices.Clone(c.Kinds)
	for i := range c.Kinds {
		c.Kinds[i].Patterns = slices.Clone(c.Kinds[i].Patterns)
	}
	return c
}

func (c Config) Kind(id string) (Kind, bool) {
	i := slices.IndexFunc(c.Kinds, func(k Kind) bool { return k.ID == id })
	if i < 0 {
		return Kind{}, false
	}
	return c.Kinds[i], true
}

func (c *Config) Validate() (map[string]*regexp.Regexp, error) {
	if d := time.Duration(c.MaxWait); d < waitMin || d > waitMax {
		return nil, errWait
	}
	res := map[string]*regexp.Regexp{}
	seen := map[string]bool{}
	for i := range c.Kinds {
		k := &c.Kinds[i]
		k.ID, k.Label = strings.TrimSpace(k.ID), strings.TrimSpace(k.Label)
		switch {
		case !idPattern.MatchString(k.ID) || seen[k.ID]:
			return nil, fmt.Errorf("%w: %q", ErrKind, k.ID)
		case k.Max < 1:
			return nil, fmt.Errorf("%s: %w", k.ID, errMax)
		case k.CPU < 0 || k.CPU > 100:
			return nil, fmt.Errorf("%s: %w", k.ID, errCPU)
		case k.MemFreeGB < 0 || k.Settle < 0:
			return nil, fmt.Errorf("%s: %w", k.ID, errNegative)
		case !slices.Contains(countKinds, k.Count):
			return nil, fmt.Errorf("%s: %w", k.ID, errCount)
		}
		seen[k.ID] = true
		k.Label = cmp.Or(k.Label, k.ID)
		k.Patterns = slices.DeleteFunc(k.Patterns, func(p string) bool { return strings.TrimSpace(p) == "" })
		for _, p := range k.Patterns {
			re, err := regexp.Compile(p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w: %w", k.ID, errPattern, err)
			}
			res[p] = re
		}
	}
	slices.SortFunc(c.Kinds, func(x, y Kind) int { return strings.Compare(x.ID, y.ID) })
	return res, nil
}

func Reset(cfg Config, kind string) (Config, error) {
	cfg = cfg.Clone()
	i := slices.IndexFunc(cfg.Kinds, func(k Kind) bool { return k.ID == kind })
	j := slices.IndexFunc(DefaultKinds(runtime.NumCPU()), func(k Kind) bool { return k.ID == kind })
	switch {
	case j < 0:
		return cfg, fmt.Errorf("%w: %q has no defaults", ErrKind, kind)
	case i < 0:
		cfg.Kinds = append(cfg.Kinds, DefaultKinds(runtime.NumCPU())[j])
	default:
		cfg.Kinds[i] = DefaultKinds(runtime.NumCPU())[j]
	}
	return cfg, nil
}
