package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/stackrox/harness-openshell/internal/status"
)

// CLI implements Gateway by shelling out to the openshell binary.
type CLI struct {
	bin string // path or name of the openshell binary
}

func New(bin string) *CLI {
	return &CLI{bin: bin}
}

func (c *CLI) CLIVersion() string {
	out, err := c.output("--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (c *CLI) CLIPath() string {
	path, err := exec.LookPath(c.bin)
	if err != nil {
		return ""
	}
	return path
}

func ParseCLIVersion(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.LastIndex(raw, "v"); i >= 0 {
		return raw[i+1:]
	}
	if i := strings.LastIndex(raw, " "); i >= 0 {
		return raw[i+1:]
	}
	return raw
}

func parseVersionParts(v string) (major, minor, patch int, ok bool) {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var err error
	major, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, 0, false
	}
	minor, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, 0, false
	}
	patch, err = strconv.Atoi(parts[2])
	if err != nil {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

func (c *CLI) CheckMinVersion(minVersion string) error {
	raw := c.CLIVersion()
	if raw == "" {
		return fmt.Errorf("could not determine openshell version")
	}
	installed := ParseCLIVersion(raw)
	iMaj, iMin, iPatch, ok := parseVersionParts(installed)
	if !ok {
		return fmt.Errorf("could not parse openshell version %q", installed)
	}
	mMaj, mMin, mPatch, ok := parseVersionParts(minVersion)
	if !ok {
		return fmt.Errorf("invalid minimum version %q", minVersion)
	}
	if iMaj < mMaj || (iMaj == mMaj && iMin < mMin) || (iMaj == mMaj && iMin == mMin && iPatch < mPatch) {
		return fmt.Errorf("openshell %s is below minimum %s (upgrade: openshell update)", installed, minVersion)
	}
	return nil
}

func (c *CLI) PolicySet(name, policyFile string) error {
	return c.passthrough("policy", "set", name, "--policy", policyFile, "--wait")
}

func (c *CLI) InferenceGet() error {
	return c.silent("inference", "get")
}

func (c *CLI) ActiveGateway() string {
	gateways, err := c.GatewayList()
	if err != nil {
		return ""
	}
	for _, g := range gateways {
		if g.Active {
			return g.Name
		}
	}
	return ""
}

func (c *CLI) ProviderGet(name string) error {
	return c.silent("provider", "get", name)
}

func (c *CLI) ProviderCreate(name, providerType string, opts ProviderCreateOpts) error {
	args := []string{"provider", "create", "--name", name, "--type", providerType}
	if opts.FromExisting {
		args = append(args, "--from-existing")
	} else if opts.FromADC {
		args = append(args, "--from-gcloud-adc")
	}
	for _, cred := range opts.Credentials {
		args = append(args, "--credential", cred)
	}
	for _, cfg := range opts.Configs {
		args = append(args, "--config", cfg)
	}
	return c.passthrough(args...)
}

func (c *CLI) ProviderDelete(name string) error {
	return c.silent("provider", "delete", name)
}

func (c *CLI) ProviderProfileImport(dir string) error {
	return c.silent("provider", "profile", "import", "--from", dir)
}

func (c *CLI) ProviderRefreshConfigure(name string, opts ProviderRefreshOpts) error {
	args := []string{"provider", "refresh", "configure", name,
		"--credential-key", opts.CredentialKey,
		"--strategy", opts.Strategy,
	}
	for _, m := range opts.Material {
		args = append(args, "--material", m)
	}
	for _, k := range opts.SecretMaterialKeys {
		args = append(args, "--secret-material-key", k)
	}
	return c.passthrough(args...)
}

func (c *CLI) ProviderRefreshRotate(name, credentialKey string) error {
	return c.silent("provider", "refresh", "rotate", name, "--credential-key", credentialKey)
}

func (c *CLI) ProviderProfileDelete(id string) error {
	return c.silent("provider", "profile", "delete", id)
}

func (c *CLI) ProviderList() ([]string, error) {
	out, err := c.output("provider", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	var records []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &records); err != nil {
		return nil, fmt.Errorf("parsing provider list: %w", err)
	}
	names := make([]string, len(records))
	for i, r := range records {
		names[i] = r.Name
	}
	return names, nil
}

func (c *CLI) InferenceRemove() error {
	return c.silent("inference", "remove")
}

func (c *CLI) InferenceSet(provider, model string) error {
	return c.passthrough("inference", "set", "--provider", provider, "--model", model, "--no-verify")
}

func (c *CLI) SettingsSet(key, value string) error {
	return c.passthrough("settings", "set", "--global", "--key", key, "--value", value, "--yes")
}

func (c *CLI) SandboxList() ([]string, error) {
	out, err := c.output("sandbox", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	var records []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &records); err != nil {
		return nil, fmt.Errorf("parsing sandbox list: %w", err)
	}
	names := make([]string, len(records))
	for i, r := range records {
		names[i] = r.Name
	}
	return names, nil
}

func (c *CLI) GatewayList() ([]GatewayInfo, error) {
	out, err := c.output("gateway", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	var records []struct {
		Name     string `json:"name"`
		Endpoint string `json:"endpoint"`
		Active   bool   `json:"active"`
	}
	if err := json.Unmarshal(out, &records); err != nil {
		return nil, fmt.Errorf("parsing gateway list: %w", err)
	}
	gateways := make([]GatewayInfo, len(records))
	for i, r := range records {
		gateways[i] = GatewayInfo{Name: r.Name, Endpoint: r.Endpoint, Active: r.Active}
	}
	return gateways, nil
}

func (c *CLI) GatewayAdd(endpoint, name string, local, insecure bool) error {
	args := []string{"gateway", "add", endpoint, "--name", name}
	if local {
		args = append(args, "--local")
	}
	if insecure {
		args = append(args, "--insecure")
	}
	return c.silent(args...)
}

func (c *CLI) GatewayRemove(name string) error {
	return c.silent("gateway", "remove", name)
}

func (c *CLI) GatewaySelect(name string) error {
	return c.silent("gateway", "select", name)
}

func (c *CLI) SandboxCreate(opts SandboxCreateOpts) error {
	args := []string{"sandbox", "create", "--name", opts.Name}
	if opts.TTY {
		args = append(args, "--tty")
	} else {
		args = append(args, "--no-tty")
	}
	if opts.From != "" {
		args = append(args, "--from", opts.From)
	}
	for _, p := range opts.Providers {
		args = append(args, "--provider", p)
	}
	if !opts.Keep {
		args = append(args, "--no-keep")
	}
	if len(opts.Uploads) > 0 {
		for _, u := range opts.Uploads {
			args = append(args, "--upload", u.Src+":"+u.Dst)
		}
		args = append(args, "--no-git-ignore")
	}
	if len(opts.Env) > 0 {
		keys := make([]string, 0, len(opts.Env))
		for k := range opts.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			args = append(args, "--env", k+"="+opts.Env[k])
		}
	}
	if len(opts.Command) > 0 {
		args = append(args, "--")
		args = append(args, opts.Command...)
	}
	return c.passthrough(args...)
}

func (c *CLI) SandboxStatus() ([]SandboxInfo, error) {
	out, err := c.output("sandbox", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	var records []struct {
		Name  string `json:"name"`
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal(out, &records); err != nil {
		return nil, fmt.Errorf("parsing sandbox list: %w", err)
	}
	infos := make([]SandboxInfo, len(records))
	for i, r := range records {
		infos[i] = SandboxInfo{Name: r.Name, Phase: r.Phase}
	}
	return infos, nil
}

func (c *CLI) SandboxConnect(name string) error {
	return c.passthrough("sandbox", "connect", name)
}

func (c *CLI) SandboxDelete(name string) error {
	return c.silent("sandbox", "delete", name)
}

// passthrough runs the CLI with stdin/stdout/stderr connected.
func (c *CLI) passthrough(args ...string) error {
	status.Cmd(c.bin, args...)
	cmd := exec.Command(c.bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// silent runs the CLI with all output discarded.
func (c *CLI) silent(args ...string) error {
	status.Cmd(c.bin, args...)
	cmd := exec.Command(c.bin, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}

// output runs the CLI and returns stdout.
func (c *CLI) output(args ...string) ([]byte, error) {
	status.Cmd(c.bin, args...)
	cmd := exec.Command(c.bin, args...)
	cmd.Stderr = io.Discard
	return cmd.Output()
}
