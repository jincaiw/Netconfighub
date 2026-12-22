package collector

import (
	"regexp"
	"strings"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/devicemodel"
	"github.com/netconfighub/netconfighub/internal/model"
)

type Collector interface {
	Collect(device model.Device) (string, error)
}

type VendorAdapter interface {
	Vendor() model.Vendor
	ShowRunningConfig() string
	ShowStartupConfig() string
	SaveConfig() string
	EnableCommand() string
	ParseOutput(raw string) (string, error)
	PromptPattern() string
}

var adapterRegistry = map[model.Vendor]VendorAdapter{}

func RegisterAdapter(adapter VendorAdapter) {
	adapterRegistry[adapter.Vendor()] = adapter
}

func GetAdapter(vendor model.Vendor) (VendorAdapter, error) {
	adapter, ok := adapterRegistry[vendor]
	if !ok {
		return nil, apperr.Wrapf(apperr.ErrModelNotFound, "不支持的厂商类型: %s", vendor)
	}
	return adapter, nil
}

type DynamicAdapter struct {
	config *devicemodel.DeviceModelConfig
}

func NewDynamicAdapter(cfg *devicemodel.DeviceModelConfig) *DynamicAdapter {
	return &DynamicAdapter{config: cfg}
}

func (a *DynamicAdapter) Vendor() model.Vendor { return model.Vendor(a.config.Vendor) }

func (a *DynamicAdapter) ShowRunningConfig() string {
	if len(a.config.Commands) > 0 {
		return a.config.Commands[0]
	}
	return ""
}

func (a *DynamicAdapter) ShowStartupConfig() string { return "" }

func (a *DynamicAdapter) SaveConfig() string { return "" }

func (a *DynamicAdapter) EnableCommand() string { return a.config.EnableCmd }

func (a *DynamicAdapter) PromptPattern() string { return a.config.PromptRegex }

func (a *DynamicAdapter) ParseOutput(raw string) (string, error) {
	if err := checkCLIOutput(raw); err != nil {
		return "", err
	}
	content := parseOutputGeneric(raw, a.ShowRunningConfig(), a.config.PromptRegex)
	if strings.TrimSpace(content) == "" {
		return "", apperr.Wrap(apperr.ErrConfigEmpty, "设备未返回配置内容")
	}
	return content, nil
}

var cliFailure = regexp.MustCompile(`(?im)^[\t ]*(?:%[ \t]*|error:[ \t]*)?(?:invalid input|unrecognized command|unknown command|authorization failed|access denied|permission denied|insufficient privileges?|ambiguous command|incomplete command|bad password|authentication failed|command not found)\b`)
var pageBreak = regexp.MustCompile(`(?im)^[ \t]*-{2,}[ \t]*more[ \t]*-{2,}`)
var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func checkCLIOutput(raw string) error {
	// Never include the raw output in a failure message. It may contain secrets.
	clean := stripANSI(raw)
	if cliFailure.MatchString(clean) {
		return apperr.Wrap(apperr.ErrCommandRejected, "设备拒绝命令，请检查型号与账号权限")
	}
	if pageBreak.MatchString(clean) {
		return apperr.Wrap(apperr.ErrCommandRejected, "设备返回分页提示，无法确认配置完整性")
	}
	return nil
}

// Bind the end of a command to the actual prompt learned at login. Config
// lines may also end with '#', '>' or a bracket, including at packet boundaries.
func learnedPrompt(greeting string, fallback *regexp.Regexp) *regexp.Regexp {
	last := strings.TrimSpace(greeting)
	last = strings.TrimSpace(last[strings.LastIndexAny(last, "\r\n")+1:])
	if last == "" || !fallback.MatchString(last) {
		return fallback
	}
	return regexp.MustCompile(`(?:^|[\r\n])` + regexp.QuoteMeta(last) + `[ \t\r\n]*$`)
}

func needsEnable(d model.Device, adapter VendorAdapter, greeting string) bool {
	if d.EnablePassword == "" || adapter.EnableCommand() == "" {
		return false
	}
	return adapter.EnableCommand() != "enable" || !strings.HasSuffix(strings.TrimSpace(greeting), "#")
}

func getDisablePagingCommands(vendor model.Vendor) []string {
	cfg, err := devicemodel.GetByVendor(string(vendor))
	if err != nil {
		return nil
	}
	return cfg.DisablePaging
}

func parseOutputGeneric(raw, command, promptPattern string) string {
	re := regexp.MustCompile(promptPattern)
	lines := strings.Split(strings.Trim(raw, "\r\n "), "\n")
	var result []string
	for i, line := range lines {
		trimmed := strings.TrimRight(line, "\r ")
		if strings.Contains(trimmed, "\x1b[") {
			trimmed = stripANSI(trimmed)
		}
		if strings.TrimSpace(trimmed) == strings.TrimSpace(command) {
			continue
		}
		if i == len(lines)-1 && re.MatchString(strings.TrimSpace(trimmed)) {
			continue
		}
		if i == 0 && re.MatchString(strings.TrimSpace(trimmed)) {
			continue
		}
		result = append(result, trimmed)
	}
	for len(result) > 0 && strings.TrimSpace(result[len(result)-1]) == "" {
		result = result[:len(result)-1]
	}
	for len(result) > 0 && strings.TrimSpace(result[0]) == "" {
		result = result[1:]
	}
	return strings.Join(result, "\n")
}

func stripANSI(s string) string {
	return ansi.ReplaceAllString(s, "")
}

func init() {
	models := devicemodel.ListModels()
	for _, cfg := range models {
		RegisterAdapter(NewDynamicAdapter(cfg))
	}
}
