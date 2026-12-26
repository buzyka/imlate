package provider

// SettingsRepository stores application settings as key/value pairs.
type SettingsRepository interface {
	// Get returns the stored value; the second result is false when the key has
	// never been saved.
	Get(key string) (string, bool, error)
	// Set creates or overwrites the value.
	Set(key, value string) error
}
