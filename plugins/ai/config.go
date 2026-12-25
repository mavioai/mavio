// The plugin's configuration: providers the administrator adds, served by
// OpenAI-compatible APIs such as Ollama's, LocalAI's, LM Studio's or vLLM's.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
)

// customModel is a model of a custom provider.
type customModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow int    `json:"context_window,omitempty"`
	MaxTokens     int    `json:"max_tokens,omitempty"`
	Reasoning     bool   `json:"reasoning,omitempty"`
	Images        bool   `json:"images,omitempty"`
}

// customProviderConfig is a provider the administrator adds.
type customProviderConfig struct {
	ID      string            `json:"id"`
	Name    string            `json:"name,omitempty"`
	BaseURL string            `json:"base_url"`
	APIKey  string            `json:"api_key,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Models  []customModel     `json:"models"`
}

// pluginConfig is the plugin's configuration.
type pluginConfig struct {
	Providers []customProviderConfig `json:"providers,omitempty"`
}

var providerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// parseConfig reads and checks a configuration; builtIn are the IDs that
// custom providers cannot take.
func parseConfig(raw string, builtIn map[string]bool) (pluginConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return pluginConfig{}, nil
	}
	var probe any
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
		return pluginConfig{}, err
	}
	if _, ok := probe.(map[string]any); !ok {
		return pluginConfig{}, errors.New("the configuration is not an object")
	}
	var cfg pluginConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return pluginConfig{}, err
	}
	seen := make(map[string]bool, len(cfg.Providers))
	for i, p := range cfg.Providers {
		at := fmt.Sprintf("providers[%d]", i)
		if !providerIDPattern.MatchString(p.ID) {
			return pluginConfig{}, fmt.Errorf("%s: id %q is invalid", at, p.ID)
		}
		if builtIn[p.ID] {
			return pluginConfig{}, fmt.Errorf("%s: %s is a built-in provider", at, p.ID)
		}
		if seen[p.ID] {
			return pluginConfig{}, fmt.Errorf("%s: %s is listed twice", at, p.ID)
		}
		seen[p.ID] = true
		u, err := url.Parse(p.BaseURL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return pluginConfig{}, fmt.Errorf("%s: base_url %q is not a URL", at, p.BaseURL)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return pluginConfig{}, fmt.Errorf("%s: base_url must be http or https", at)
		}
		if len(p.Models) == 0 {
			return pluginConfig{}, fmt.Errorf("%s: models are required", at)
		}
		for j, m := range p.Models {
			if m.ID == "" {
				return pluginConfig{}, fmt.Errorf("%s.models[%d]: id is required", at, j)
			}
		}
	}
	return cfg, nil
}

// keyAuth resolves a stored key first, then the configured one; a keyless
// server gets a placeholder, as OpenAI's client requires a key.
func keyAuth(name, key string) *ai.APIKeyAuth {
	return &ai.APIKeyAuth{
		Name: name + " API key",
		Login: func(ctx context.Context, interaction ai.AuthInteraction) (ai.Credential, error) {
			v, err := interaction.Prompt(ctx, ai.AuthSecretPrompt{
				Message: fmt.Sprintf("Enter the %s API key", name),
			})
			if err != nil {
				return ai.Credential{}, err
			}
			return ai.Credential{Type: ai.CredentialAPIKey, Key: v}, nil
		},
		Resolve: func(_ context.Context, input ai.APIKeyAuthInput) (*ai.AuthResult, error) {
			if input.Credential != nil && input.Credential.Key != "" {
				return &ai.AuthResult{
					Auth:          ai.ModelAuth{APIKey: input.Credential.Key},
					Source:        "stored credential",
					SourcePresent: true,
				}, nil
			}
			if key != "" {
				return &ai.AuthResult{
					Auth:          ai.ModelAuth{APIKey: key},
					Source:        "configuration",
					SourcePresent: true,
				}, nil
			}
			return &ai.AuthResult{
				Auth:          ai.ModelAuth{APIKey: "none"},
				Source:        "keyless",
				SourcePresent: true,
			}, nil
		},
	}
}

// customProvider builds a provider the administrator added.
func customProvider(p customProviderConfig) *ai.ModelsProvider {
	name := p.Name
	if name == "" {
		name = p.ID
	}
	models := make([]ai.AnyModel, 0, len(p.Models))
	for _, m := range p.Models {
		modelName := m.Name
		if modelName == "" {
			modelName = m.ID
		}
		ctxWindow := m.ContextWindow
		if ctxWindow <= 0 {
			ctxWindow = 128_000
		}
		maxTokens := m.MaxTokens
		if maxTokens <= 0 {
			maxTokens = 16_384
		}
		input := []ai.ModelInputModality{ai.ModelInputText}
		if m.Images {
			input = append(input, ai.ModelInputImage)
		}
		models = append(models, &ai.Model{
			ID:          m.ID,
			DisplayName: modelName,
			ProviderMeta: ai.ProviderMetadata{
				ProviderID: p.ID,
				API:        ai.APIOpenAICompletions,
				BaseURL:    p.BaseURL,
				Reasoning:  m.Reasoning,
			},
			Capabilities: ai.ModelCapabilities{
				SupportsImages:  m.Images,
				SupportsToolUse: true,
				ContextWindow:   ctxWindow,
				MaxOutputTokens: maxTokens,
			},
			Input: input,
		})
	}
	var headers ai.ProviderHeaders
	if len(p.Headers) > 0 {
		headers = ai.ProviderHeadersFromStrings(p.Headers)
	}
	return ai.CreateProvider(ai.CreateProviderOptions{
		ID:      p.ID,
		Name:    &name,
		BaseURL: p.BaseURL,
		Headers: headers,
		Auth:    ai.ProviderAuth{APIKey: keyAuth(name, p.APIKey)},
		Models:  models,
		API:     ai.OpenAICompletionsAPI(),
	})
}
