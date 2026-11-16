package main

import (
	"fmt"
	"net/url"
	"os"

	"github.com/prometheus/common/model"
	"gopkg.in/yaml.v2"
)

type SDConfig struct {
	RefreshInterval model.Duration `yaml:"refresh_interval,omitempty"`
	Port            int            `yaml:"port,omitempty"`
	TagSeparator    string         `yaml:"tag_separator,omitempty"`
	Tailnet         string         `yaml:"tailnet"`
	URL             string         `yaml:"api_url"`
	APIToken        string         `yaml:"api_token,omitempty"`
}

// UnmarshalYAML implements the yaml.Unmarshaler interface.
func (c *SDConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	*c = DefaultSDConfig
	type plain SDConfig
	err := unmarshal((*plain)(c))
	if err != nil {
		return err
	}
	if c.URL == "" {
		return fmt.Errorf("URL is missing")
	}
	parsedURL, err := url.Parse(c.URL)
	if err != nil {
		return err
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("URL scheme must be 'http' or 'https'")
	}
	if parsedURL.Host == "" {
		return fmt.Errorf("host is missing in URL")
	}
	return nil
}

// loadConfig reads the SDConfig from path. The API token can be overridden
// with the TAILFIRE_API_TOKEN environment variable.
func loadConfig(path string) (*SDConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	cfg := DefaultSDConfig
	if err := yaml.UnmarshalStrict(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}
	if token, ok := os.LookupEnv("TAILFIRE_API_TOKEN"); ok {
		cfg.APIToken = token
	}
	if cfg.APIToken == "" {
		return nil, fmt.Errorf("API token is missing")
	}
	return &cfg, nil
}
