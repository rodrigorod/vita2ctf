package mapper

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/vita2ctf/vita2ctf/configs"
)

// MappingConfig describes the JSON mapping between PS Vita assets and PSP XMB targets.
type MappingConfig struct {
	Version          string      `json:"version"`
	DefaultFallbacks []string    `json:"default_fallbacks"`
	Icons            []IconRule  `json:"icons"`
	Sounds           []SoundRule `json:"sounds"`
}

// IconRule links a PS Vita icon identifier (and XML tags) to one or more PSP XMB RCO targets.
type IconRule struct {
	VitaID          string      `json:"vita_id"`
	VitaXMLTags     []string    `json:"vita_xml_tags"`
	FallbackVitaIDs []string    `json:"fallback_vita_ids"`
	Targets         []PSPTarget `json:"targets"`
}

// PSPTarget describes a specific texture resource inside a PSP RCO file.
type PSPTarget struct {
	RCO          string `json:"rco"`
	ResourceName string `json:"resource_name"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Category     string `json:"category"`
	Description  string `json:"description"`
}

// SoundRule links a PS Vita sound identifier to a PSP RCO sound resource.
type SoundRule struct {
	VitaID       string `json:"vita_id"`
	RCO          string `json:"rco"`
	ResourceName string `json:"resource_name"`
	Description  string `json:"description"`
}

// ResolvedIcon represents a mapped PSP icon target together with the Vita source file that will feed it.
type ResolvedIcon struct {
	Target          PSPTarget
	RequestedVitaID string
	ResolvedVitaID  string
	SourcePath      string
	UsedFallback    bool
}

// ResolvedSound represents a mapped PSP sound target with its Vita source audio file.
type ResolvedSound struct {
	Rule       SoundRule
	SourcePath string
}

// ResolutionResult aggregates resolved assets and missing entries for diagnostics.
type ResolutionResult struct {
	Icons         []ResolvedIcon
	Sounds        []ResolvedSound
	MissingIcons  []string
	MissingSounds []string
}

// Mapper resolves PS Vita theme assets onto PSP XMB targets using a MappingConfig.
type Mapper struct {
	cfg          MappingConfig
	tagsByVitaID map[string][]string
	vitaIDByTag  map[string]string
}

// LoadDefault parses the embedded default icon mapping.
func LoadDefault() (*Mapper, error) {
	return Parse(configs.DefaultIconMappingJSON)
}

// LoadFromFile reads and parses a custom JSON mapping file from disk.
func LoadFromFile(path string) (*Mapper, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mapping file %q: %w", path, err)
	}
	return Parse(data)
}

// Load loads a custom mapping file when customPath is non-empty, or the embedded default otherwise.
func Load(customPath string) (*Mapper, error) {
	if strings.TrimSpace(customPath) == "" {
		return LoadDefault()
	}
	return LoadFromFile(customPath)
}

// Parse validates and constructs a Mapper from raw JSON bytes.
func Parse(data []byte) (*Mapper, error) {
	var cfg MappingConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("decode mapping JSON: %w", err)
	}
	if len(cfg.Icons) == 0 {
		return nil, fmt.Errorf("mapping config contains no icon rules")
	}

	tagsByID := make(map[string][]string, len(cfg.Icons))
	idByTag := make(map[string]string)

	for i, rule := range cfg.Icons {
		if strings.TrimSpace(rule.VitaID) == "" {
			return nil, fmt.Errorf("icon rule #%d has empty vita_id", i)
		}
		if len(rule.Targets) == 0 {
			return nil, fmt.Errorf("icon rule %q has no targets", rule.VitaID)
		}
		for j, t := range rule.Targets {
			if strings.TrimSpace(t.RCO) == "" || strings.TrimSpace(t.ResourceName) == "" {
				return nil, fmt.Errorf("icon rule %q target #%d requires rco and resource_name", rule.VitaID, j)
			}
			if t.Width <= 0 || t.Height <= 0 {
				return nil, fmt.Errorf("icon rule %q target %q has invalid dimensions %dx%d", rule.VitaID, t.ResourceName, t.Width, t.Height)
			}
		}
		tagsByID[rule.VitaID] = rule.VitaXMLTags
		for _, tag := range rule.VitaXMLTags {
			idByTag[strings.ToLower(tag)] = rule.VitaID
		}
	}

	return &Mapper{
		cfg:          cfg,
		tagsByVitaID: tagsByID,
		vitaIDByTag:  idByTag,
	}, nil
}

// Config returns a copy of the loaded mapping configuration.
func (m *Mapper) Config() MappingConfig {
	return m.cfg
}

// VitaIDForXMLTag returns the normalized Vita icon ID associated with an XML tag name.
func (m *Mapper) VitaIDForXMLTag(xmlTag string) (string, bool) {
	id, ok := m.vitaIDByTag[strings.ToLower(strings.TrimSpace(xmlTag))]
	return id, ok
}

// Resolve maps available Vita icons and sounds to PSP targets, applying per-rule and global fallbacks.
// availableIcons keys can be normalized Vita IDs (e.g. "settings") or raw XML tag names (e.g. "m_settings").
func (m *Mapper) Resolve(availableIcons map[string]string, availableSounds map[string]string) ResolutionResult {
	normalizedIcons := m.normalizeKeys(availableIcons)
	normalizedSounds := make(map[string]string, len(availableSounds))
	for k, v := range availableSounds {
		if strings.TrimSpace(v) != "" {
			normalizedSounds[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}

	var result ResolutionResult

	for _, rule := range m.cfg.Icons {
		resolvedID, srcPath, usedFallback, ok := m.findIconSource(rule, normalizedIcons)
		if !ok {
			result.MissingIcons = append(result.MissingIcons, rule.VitaID)
			continue
		}
		for _, target := range rule.Targets {
			result.Icons = append(result.Icons, ResolvedIcon{
				Target:          target,
				RequestedVitaID: rule.VitaID,
				ResolvedVitaID:  resolvedID,
				SourcePath:      srcPath,
				UsedFallback:    usedFallback,
			})
		}
	}

	for _, rule := range m.cfg.Sounds {
		srcPath, ok := normalizedSounds[strings.ToLower(rule.VitaID)]
		if !ok || strings.TrimSpace(srcPath) == "" {
			result.MissingSounds = append(result.MissingSounds, rule.VitaID)
			continue
		}
		result.Sounds = append(result.Sounds, ResolvedSound{
			Rule:       rule,
			SourcePath: srcPath,
		})
	}

	return result
}

func (m *Mapper) normalizeKeys(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)*2)
	for rawKey, val := range in {
		if strings.TrimSpace(val) == "" {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(rawKey))
		out[k] = val
		if vitaID, ok := m.vitaIDByTag[k]; ok {
			if _, exists := out[strings.ToLower(vitaID)]; !exists {
				out[strings.ToLower(vitaID)] = val
			}
		}
	}
	return out
}

func (m *Mapper) lookupByVitaID(vitaID string, normalizedIcons map[string]string) (string, bool) {
	if p, ok := normalizedIcons[strings.ToLower(vitaID)]; ok {
		return p, true
	}
	for _, tag := range m.tagsByVitaID[vitaID] {
		if p, ok := normalizedIcons[strings.ToLower(tag)]; ok {
			return p, true
		}
	}
	return "", false
}

func (m *Mapper) findIconSource(rule IconRule, normalizedIcons map[string]string) (resolvedID, path string, usedFallback, ok bool) {
	if p, found := m.lookupByVitaID(rule.VitaID, normalizedIcons); found {
		return rule.VitaID, p, false, true
	}
	for _, fb := range rule.FallbackVitaIDs {
		if p, found := m.lookupByVitaID(fb, normalizedIcons); found {
			return fb, p, true, true
		}
	}
	for _, fb := range m.cfg.DefaultFallbacks {
		if p, found := m.lookupByVitaID(fb, normalizedIcons); found {
			return fb, p, true, true
		}
	}
	return "", "", false, false
}
