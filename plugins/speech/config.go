// The plugin's settings (docs/plugins.md §8.16): the recognizers, voices and
// transcribers the administrator configured, each from a service the plugin
// bundles, with an ID the server generates.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// engineConfig is a configured recognizer, voice or transcriber.
type engineConfig struct {
	ID       string
	Service  string
	Name     string
	Enabled  bool
	Settings map[string]any
}

// pluginConfig holds all configured engines.
type pluginConfig struct {
	Recognizers  []engineConfig
	Voices       []engineConfig
	Transcribers []engineConfig
}

func parseEngineList(raw any, services map[string]serviceDef, kind string) ([]engineConfig, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a list", kind)
	}
	out := make([]engineConfig, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("a %s entry is not an object", kind)
		}
		service, _ := m["service"].(string)
		if _, exists := services[service]; !exists {
			return nil, fmt.Errorf("%s: unknown service %q", kind, service)
		}
		var settings map[string]any
		if rawSettings, has := m["settings"]; has && rawSettings != nil {
			s, ok := rawSettings.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: the settings of %s are not an object", kind, service)
			}
			settings = s
		} else {
			settings = map[string]any{}
		}
		enabled := true
		if rawEnabled, has := m["enabled"]; has {
			if b, ok := rawEnabled.(bool); ok {
				enabled = b
			}
		}
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		out = append(out, engineConfig{
			ID:       id,
			Service:  service,
			Name:     name,
			Enabled:  enabled,
			Settings: settings,
		})
	}
	return out, nil
}

// parseConfig parses the JSON settings against the catalog's services.
func parseConfig(raw string, cat *serviceCatalog) (pluginConfig, error) {
	if cat == nil {
		cat = defaultCatalog()
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = "{}"
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return pluginConfig{}, err
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return pluginConfig{}, errors.New("the configuration is not an object")
	}
	recognizers, err := parseEngineList(obj["recognizers"], cat.recognition, "recognizers")
	if err != nil {
		return pluginConfig{}, err
	}
	voices, err := parseEngineList(obj["voices"], cat.synthesis, "voices")
	if err != nil {
		return pluginConfig{}, err
	}
	transcribers, err := parseEngineList(obj["transcribers"], cat.transcription, "transcribers")
	if err != nil {
		return pluginConfig{}, err
	}
	return pluginConfig{
		Recognizers:  recognizers,
		Voices:       voices,
		Transcribers: transcribers,
	}, nil
}
