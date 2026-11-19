package core

import (
	"errors"
	"testing"
)

func TestServerSettingsValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ServerSettings)
		ok     bool
	}{
		{"defaults", func(*ServerSettings) {}, true},
		{"base URL", func(s *ServerSettings) { s.Network.BaseURL = "/mavio" }, true},
		{"nested base URL", func(s *ServerSettings) { s.Network.BaseURL = "/apps/mavio" }, true},
		{"base URL with a slash", func(s *ServerSettings) { s.Network.BaseURL = "/mavio/" }, false},
		{"relative base URL", func(s *ServerSettings) { s.Network.BaseURL = "mavio" }, false},
		{"base URL with a query", func(s *ServerSettings) { s.Network.BaseURL = "/mavio?x" }, false},
		{"root base URL", func(s *ServerSettings) { s.Network.BaseURL = "/" }, false},
		{"HTTPS without a certificate", func(s *ServerSettings) { s.Network.HTTPSPort = 8920 }, true},
		{"HTTPS without a key", func(s *ServerSettings) { s.Network.CertificatePath = "/c.pem" }, false},
		{"HTTPS", func(s *ServerSettings) {
			s.Network.HTTPSPort, s.Network.CertificatePath, s.Network.KeyPath = 8920, "/c.pem", "/k.pem"
		}, true},
		{"no proxy for images", func(s *ServerSettings) { s.Network.Proxies.Images = "" }, true},
		{"a proxy for mavio.dev", func(s *ServerSettings) { s.Network.Proxies.MavioDev = NewID().String() }, true},
		{"an unknown proxy for ACME", func(s *ServerSettings) { s.Network.Proxies.ACME = "office" }, false},
		{"a plugin's proxy", func(s *ServerSettings) {
			s.PluginProxies = map[string]string{"dev.mavio.scraper-tmdb": NewID().String(), "dev.mavio.ratings": ""}
		}, true},
		{"a plugin's unknown proxy", func(s *ServerSettings) { s.PluginProxies = map[string]string{"dev.mavio.scraper-tmdb": "office"} }, false},
		{"unknown acceleration", func(s *ServerSettings) { s.Transcoding.HardwareAcceleration = "qsv" }, false},
		{"unknown preset", func(s *ServerSettings) { s.Transcoding.EncoderPreset = "warp" }, false},
		{"CRF", func(s *ServerSettings) { s.Transcoding.H264CRF = 52 }, false},
		{"relative transcode folder", func(s *ServerSettings) { s.Transcoding.TranscodeDir = "tmp" }, false},
		{"Windows transcode folder", func(s *ServerSettings) { s.Transcoding.TranscodeDir = `D:\transcodes` }, true},
		{"downmix boost", func(s *ServerSettings) { s.Transcoding.DownmixBoost = 4 }, false},
		{"catalog", func(s *ServerSettings) { s.PluginCatalogs = []string{"https://example.com/catalog.json"} }, true},
		{"metadata language and country", func(s *ServerSettings) { s.Metadata = MetadataSettings{PreferredLanguage: "de", Country: "DE"} }, true},
		{"no metadata language or country", func(s *ServerSettings) { s.Metadata = MetadataSettings{} }, true},
		{"metadata language of a region", func(s *ServerSettings) { s.Metadata.PreferredLanguage = "en-US" }, false},
		{"lower-case metadata country", func(s *ServerSettings) { s.Metadata.Country = "de" }, false},
		{"catalog without a scheme", func(s *ServerSettings) { s.PluginCatalogs = []string{"example.com/catalog.json"} }, false},
		{"catalog file", func(s *ServerSettings) { s.PluginCatalogs = []string{"file:///src/mavio/plugins/catalog.json"} }, true},
		{"catalog file on a host", func(s *ServerSettings) { s.PluginCatalogs = []string{"file://nas/plugins/catalog.json"} }, false},
		{"adult model", func(s *ServerSettings) { s.AI.AdultModel = "ai/ollama/qwen3" }, true},
		{"adult model without a provider", func(s *ServerSettings) { s.AI.AdultModel = "qwen3" }, false},
		{"catalog of another scheme", func(s *ServerSettings) { s.PluginCatalogs = []string{"ftp://example.com/catalog.json"} }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultServerSettings()
			tt.change(&s)
			err := s.Validate()
			if (err == nil) != tt.ok || err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("Validate() = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestAISettingsAllowsAdult(t *testing.T) {
	tests := []struct {
		adult, model string
		want         bool
	}{
		{"", "ai/openai/gpt-5", false},
		{"", "", false},
		{"ai/ollama/qwen3", "ai/openai/gpt-5", false},
		{"ai/ollama/qwen3", "ai/ollama/qwen3", true},
	}
	for _, tt := range tests {
		a := AISettings{AdultModel: tt.adult}
		if got := a.AllowsAdult(tt.model); got != tt.want {
			t.Errorf("AllowsAdult(%q) with %q: got = %v, want = %v", tt.model, tt.adult, got, tt.want)
		}
	}
}

func TestSeverityAtLeast(t *testing.T) {
	if !SeverityError.AtLeast(SeverityWarning) || SeverityInfo.AtLeast(SeverityWarning) || !SeverityInfo.AtLeast(SeverityInfo) {
		t.Error("AtLeast")
	}
}

func TestAccountSettings(t *testing.T) {
	tests := []struct {
		name    string
		a       AccountSettings
		ok      bool
		claimed bool
	}{
		{"unset", AccountSettings{}, true, false},
		{"standalone", AccountSettings{Mode: AccountModeStandalone}, true, false},
		{"unclaimed", AccountSettings{Mode: AccountModeMavioDev, Cursor: 3}, true, false},
		{"claimed", AccountSettings{Mode: AccountModeMavioDev, Administrator: "acct", Cursor: 3}, true, true},
		{"unknown mode", AccountSettings{Mode: "ldap"}, false, false},
		{"claimed standalone", AccountSettings{Mode: AccountModeStandalone, Administrator: "acct"}, false, false},
		{"standalone with a cursor", AccountSettings{Mode: AccountModeStandalone, Cursor: 1}, false, false},
		{"negative cursor", AccountSettings{Mode: AccountModeMavioDev, Cursor: -1}, false, false},
	}
	for _, tt := range tests {
		if err := tt.a.Validate(); (err == nil) != tt.ok || err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: Validate = %v, want ok = %v", tt.name, err, tt.ok)
		}
		if got := tt.a.Claimed(); got != tt.claimed {
			t.Errorf("%s: Claimed = %v, want = %v", tt.name, got, tt.claimed)
		}
	}
}
