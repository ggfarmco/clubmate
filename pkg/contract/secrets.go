package contract

import (
	"slices"
	"strings"
)

const (
	SecretsCallerEnv = "CLUBMATE_SECRETS_CALLER"
	SecretsURLEnv    = "CLUBMATE_SECRETS_URL"

	SecretRunLock = "lock"

	DotenvFIFO = "fifo"
	DotenvFile = "file"
)

type SecretRun struct {
	Run   string            `json:"run"`
	Env   map[string]string `json:"env"`
	Mask  []SecretMask      `json:"mask,omitempty"`
	Dir   string            `json:"dir,omitempty"`
	Keys  [][]byte          `json:"keys,omitempty"`
	Files []SecretFile      `json:"files,omitempty"`

	Dotenv *SecretDotenv `json:"dotenv,omitempty"`
}

type SecretDotenv struct {
	Path    string `json:"path"`
	Mode    string `json:"mode"`
	Content []byte `json:"content"`
}

type SecretRunDotenv struct {
	Token  string `json:"token"`
	Run    string `json:"run"`
	Dev    uint64 `json:"dev,string"`
	Ino    uint64 `json:"ino,string"`
	Leak   bool   `json:"leak,omitempty"`
	Reader string `json:"reader,omitempty"`
}

type SecretFile struct {
	Env     string `json:"env"`
	Name    string `json:"name"`
	Content []byte `json:"content"`
}

type SecretMask struct {
	Name   string `json:"name"`
	Secret []byte `json:"secret"`
}

type SecretRunBegin struct {
	Token   string   `json:"token"`
	Secrets []string `json:"secrets,omitempty"`
	Profile string   `json:"profile,omitempty"`
	Dotenv  string   `json:"dotenv,omitempty"`
	Argv    []string `json:"argv"`
	Path    string   `json:"path"`
	Cwd     string   `json:"cwd"`
}

type SecretRunEnd struct {
	Token      string `json:"token"`
	Run        string `json:"run"`
	Exit       int    `json:"exit"`
	DurationMS int64  `json:"durationMs"`
}

type SecretSign struct {
	Token   string `json:"token"`
	Key     string `json:"key"`
	Format  string `json:"format"`
	Payload string `json:"payload"`
}

func StripSecretsCaller(env []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == SecretsCallerEnv || name == SecretsURLEnv
	})
}

type MaskedText struct {
	Text   string   `json:"text"`
	Names  []string `json:"names,omitempty"`
	Values int      `json:"values,omitempty"`
}

type MaskedFile struct {
	Bytes   int64    `json:"bytes"`
	Names   []string `json:"names,omitempty"`
	Skipped bool     `json:"skipped,omitempty"`
}
