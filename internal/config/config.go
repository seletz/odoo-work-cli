package config

import (
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// KeysConfig maps action names to key binding strings.
// Each action maps to one or more key strings (e.g. "q", "ctrl+c").
type KeysConfig map[string][]string

// UnmarshalTOML normalizes TOML values: a single string becomes a
// one-element slice, and an array of strings stays as-is.
func (kc *KeysConfig) UnmarshalTOML(data interface{}) error {
	m, ok := data.(map[string]interface{})
	if !ok {
		return fmt.Errorf("keys: expected table, got %T", data)
	}
	result := make(KeysConfig, len(m))
	for action, val := range m {
		switch v := val.(type) {
		case string:
			result[action] = []string{v}
		case []interface{}:
			keys := make([]string, 0, len(v))
			for _, elem := range v {
				s, ok := elem.(string)
				if !ok {
					return fmt.Errorf("keys.%s: expected string element, got %T", action, elem)
				}
				keys = append(keys, s)
			}
			result[action] = keys
		default:
			return fmt.Errorf("keys.%s: expected string or array, got %T", action, val)
		}
	}
	*kc = result
	return nil
}

// ConfigReader provides access to configuration values.
type ConfigReader interface {
	OdooURL() string
	OdooDatabase() string
	OdooUsername() string
	OdooPassword() string
}

// ExtraField describes a custom Odoo field to fetch for a model.
type ExtraField struct {
	Name  string `toml:"name"`  // display name (e.g. "product_owner")
	Field string `toml:"field"` // Odoo field name (e.g. "x_studio_productowner")
	Type  string `toml:"type"`  // Odoo type: many2one, char, boolean, integer, float
}

// Filter describes a default query filter for a model.
type Filter struct {
	Field string `toml:"field"` // Odoo field path (e.g. "company_id.name")
	Op    string `toml:"op"`    // comparison operator (e.g. "=", "!=", "ilike")
	Value string `toml:"value"` // filter value
}

// ModelConfig holds per-model configuration.
type ModelConfig struct {
	ExtraFields []ExtraField `toml:"extra_fields"`
	Filters     []Filter     `toml:"filters"`
}

// DefaultBundesland is the default German federal state for holidays.
const DefaultBundesland = "Baden-Württemberg"

// HoursLimits holds threshold values for hour coloring in the TUI.
type HoursLimits struct {
	DailyLow   float64 `toml:"daily_low"`   // below this: yellow (default 6)
	DailyHigh  float64 `toml:"daily_high"`  // above this: red (default 9)
	WeeklyLow  float64 `toml:"weekly_low"`  // below this: yellow (default 35)
	WeeklyHigh float64 `toml:"weekly_high"` // above this: red (default 40)
}

// DefaultHoursLimits returns the default work hour thresholds.
func DefaultHoursLimits() HoursLimits {
	return HoursLimits{
		DailyLow:   6,
		DailyHigh:  9,
		WeeklyLow:  35,
		WeeklyHigh: 40,
	}
}

// Config holds the application configuration.
type Config struct {
	URL         string `toml:"url"`
	Database    string `toml:"database"`
	Username    string `toml:"username"`
	Password    string `toml:"-"`
	WebPassword string `toml:"-"`
	TOTPSecret  string `toml:"-"`
	// WebPasswordUnresolved is derived from the secret report by Discover:
	// the web password is a requested op:// reference that 1Password could
	// not deliver (SecretStatus.Unreachable).
	WebPasswordUnresolved bool                   `toml:"-"`
	OPSecrets             *OPSecrets             `toml:"op_secrets"`
	Models                map[string]ModelConfig `toml:"models"`
	Hours                 HoursLimits            `toml:"hours"`
	Keys                  KeysConfig             `toml:"keys"`
	Bundesland            string                 `toml:"bundesland"`     // German federal state for holidays (e.g. "Bayern")
	CompanyColors         map[string]string      `toml:"company_colors"` // company name → lipgloss color string
	Aliases               Aliases                `toml:"aliases"`        // short name → "PROJECT" or "PROJECT/TASK" IDs
	Mapping               []CategoryMapping      `toml:"mapping,omitempty"`
	Attendance            AttendanceConfig       `toml:"attendance"` // pinned attendance employee (#134)
	// OPTimeout is the timeout of the op inject call, a Go duration;
	// ODOO_OP_TIMEOUT overrides it (ResolveOPTimeout).
	OPTimeout string `toml:"op_timeout,omitempty"`
}

func (c *Config) OdooURL() string         { return c.URL }
func (c *Config) OdooDatabase() string    { return c.Database }
func (c *Config) OdooUsername() string    { return c.Username }
func (c *Config) OdooPassword() string    { return c.Password }
func (c *Config) OdooWebPassword() string { return c.WebPassword }

// LoadFromEnv reads configuration from environment variables.
// It reads whatever env vars are set without requiring any.
// Use Validate to check that all required fields are present.
func LoadFromEnv() *Config {
	return &Config{
		URL:         os.Getenv("ODOO_URL"),
		Database:    os.Getenv("ODOO_DATABASE"),
		Username:    os.Getenv("ODOO_USERNAME"),
		Password:    os.Getenv("ODOO_PASSWORD"),
		WebPassword: os.Getenv("ODOO_WEB_PASSWORD"),
		TOTPSecret:  os.Getenv("ODOO_TOTP_SECRET"),
		Hours:       DefaultHoursLimits(),
		Bundesland:  DefaultBundesland,
	}
}

// ApplyDefaults fills in zero-valued fields with defaults.
func (c *Config) ApplyDefaults() {
	d := DefaultHoursLimits()
	if c.Hours.DailyLow == 0 {
		c.Hours.DailyLow = d.DailyLow
	}
	if c.Hours.DailyHigh == 0 {
		c.Hours.DailyHigh = d.DailyHigh
	}
	if c.Hours.WeeklyLow == 0 {
		c.Hours.WeeklyLow = d.WeeklyLow
	}
	if c.Hours.WeeklyHigh == 0 {
		c.Hours.WeeklyHigh = d.WeeklyHigh
	}
	if c.Bundesland == "" {
		c.Bundesland = DefaultBundesland
	}
}

// Validate checks that all required configuration fields are set.
// Returns an error listing missing fields.
func (c *Config) Validate() error {
	var missing []string
	if c.URL == "" {
		missing = append(missing, "URL (ODOO_URL)")
	}
	if c.Database == "" {
		missing = append(missing, "Database (ODOO_DATABASE)")
	}
	if c.Username == "" {
		missing = append(missing, "Username (ODOO_USERNAME)")
	}
	if c.Password == "" {
		missing = append(missing, "Password (ODOO_PASSWORD)")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config fields: %s", strings.Join(missing, ", "))
	}
	return CheckAliases(c.Aliases)
}

// LoadFromTOML reads configuration from a TOML file.
// Returns an error if the file contains a password key — passwords
// must come from environment variables only, never from config files.
func LoadFromTOML(path string) (*Config, error) {
	cfg := &Config{}
	meta, err := toml.DecodeFile(path, cfg)
	if err != nil {
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}
	if meta.IsDefined("password") {
		return nil, fmt.Errorf("config file %s contains a password field; passwords must be set via ODOO_PASSWORD env var, not in config files", path)
	}
	if err := validateMappings(meta, cfg.Mapping); err != nil {
		return nil, fmt.Errorf("config file %s: %w", path, err)
	}
	if meta.IsDefined("op_timeout") {
		if _, err := parseOPTimeout(cfg.OPTimeout); err != nil {
			return nil, fmt.Errorf("config file %s: op_timeout = %q: %w", path, cfg.OPTimeout, err)
		}
	}
	if err := cfg.Attendance.Check(); err != nil {
		return nil, fmt.Errorf("config file %s: %w", path, err)
	}
	cfg.ApplyDefaults()
	return cfg, nil
}

// Merge overlays values from other onto c. Non-empty fields in other
// take precedence. Model configs from other are merged key-by-key,
// with overlay models replacing base models of the same name.
func (c *Config) Merge(other *Config) {
	if other.URL != "" {
		c.URL = other.URL
	}
	if other.Database != "" {
		c.Database = other.Database
	}
	if other.Username != "" {
		c.Username = other.Username
	}
	if other.Password != "" {
		c.Password = other.Password
	}
	if other.WebPassword != "" {
		c.WebPassword = other.WebPassword
	}
	if other.TOTPSecret != "" {
		c.TOTPSecret = other.TOTPSecret
	}
	if other.Bundesland != "" {
		c.Bundesland = other.Bundesland
	}
	if other.OPTimeout != "" {
		c.OPTimeout = other.OPTimeout
	}
	// The table is replaced as a whole: employee_id and company exclude
	// each other, so a closer file's pin replaces the other kind too.
	if other.Attendance.Pinned() {
		c.Attendance = other.Attendance
	}
	if other.OPSecrets != nil {
		if c.OPSecrets == nil {
			c.OPSecrets = &OPSecrets{}
		}
		if other.OPSecrets.URL != "" {
			c.OPSecrets.URL = other.OPSecrets.URL
		}
		if other.OPSecrets.Database != "" {
			c.OPSecrets.Database = other.OPSecrets.Database
		}
		if other.OPSecrets.Username != "" {
			c.OPSecrets.Username = other.OPSecrets.Username
		}
		if other.OPSecrets.APIKey != "" {
			c.OPSecrets.APIKey = other.OPSecrets.APIKey
		}
		if other.OPSecrets.Password != "" {
			c.OPSecrets.Password = other.OPSecrets.Password
		}
		if other.OPSecrets.TOTPSecret != "" {
			c.OPSecrets.TOTPSecret = other.OPSecrets.TOTPSecret
		}
	}
	if other.Hours.DailyLow != 0 {
		c.Hours.DailyLow = other.Hours.DailyLow
	}
	if other.Hours.DailyHigh != 0 {
		c.Hours.DailyHigh = other.Hours.DailyHigh
	}
	if other.Hours.WeeklyLow != 0 {
		c.Hours.WeeklyLow = other.Hours.WeeklyLow
	}
	if other.Hours.WeeklyHigh != 0 {
		c.Hours.WeeklyHigh = other.Hours.WeeklyHigh
	}
	if other.Keys != nil {
		if c.Keys == nil {
			c.Keys = make(KeysConfig)
		}
		for action, keys := range other.Keys {
			c.Keys[action] = keys
		}
	}
	if other.CompanyColors != nil {
		if c.CompanyColors == nil {
			c.CompanyColors = make(map[string]string)
		}
		for name, color := range other.CompanyColors {
			c.CompanyColors[name] = color
		}
	}
	c.Mapping = mergeMappings(c.Mapping, other.Mapping)
	if other.Aliases != nil {
		if c.Aliases == nil {
			c.Aliases = make(Aliases)
		}
		maps.Copy(c.Aliases, other.Aliases)
	}
	if other.Models != nil {
		if c.Models == nil {
			c.Models = make(map[string]ModelConfig)
		}
		for k, overlay := range other.Models {
			base, exists := c.Models[k]
			if !exists {
				c.Models[k] = overlay
				continue
			}
			if len(overlay.ExtraFields) > 0 {
				base.ExtraFields = overlay.ExtraFields
			}
			base.Filters = mergeFilters(base.Filters, overlay.Filters)
			c.Models[k] = base
		}
	}
}

// mergeFilters accumulates filters from base and overlay.
// If overlay has a filter with the same Field as a base filter, the overlay
// entry replaces the base entry.
func mergeFilters(base, overlay []Filter) []Filter {
	if len(overlay) == 0 {
		return base
	}
	if len(base) == 0 {
		return overlay
	}
	// Build result starting from base, replacing same-field entries.
	overrideFields := make(map[string]Filter, len(overlay))
	for _, f := range overlay {
		overrideFields[f.Field] = f
	}
	var result []Filter
	seen := make(map[string]bool)
	for _, f := range base {
		if ov, ok := overrideFields[f.Field]; ok {
			result = append(result, ov)
			seen[f.Field] = true
		} else {
			result = append(result, f)
		}
	}
	for _, f := range overlay {
		if !seen[f.Field] {
			result = append(result, f)
		}
	}
	return result
}
