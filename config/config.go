package config

import (
	"os"
	"strconv"
	"strings"
)

// AppConfig holds all application configuration values.
type AppConfig struct {
	ServerPort       string
	AllowedOrigins   string
	EnableUtilSign   bool
	SignerPrivateKey string
	DefaultNetwork   string
	RpcUrl           string
	// DevNodeUrls overrides the built-in direct cluster node endpoints, in
	// order (the i-th URL replaces dev-node(i+1)). Empty means "use the
	// built-in list".
	DevNodeUrls   []string
	ChainId       uint64
	EnableBodyLog bool
}

// LoadConfig reads configuration from environment variables with sensible defaults.
func LoadConfig() *AppConfig {
	return &AppConfig{
		ServerPort:       getEnv("SERVER_PORT", "8080"),
		AllowedOrigins:   getEnv("ALLOWED_ORIGINS", "*"),
		EnableUtilSign:   getEnvBool("ENABLE_UTIL_SIGN", false),
		SignerPrivateKey: getEnv("SIGNER_PRIVATE_KEY", ""),
		DefaultNetwork:   getEnv("DEFAULT_NETWORK", "devNet"),
		RpcUrl:           getEnv("MILON_RPC_URL", ""),
		DevNodeUrls:      getEnvList("MILON_DEV_NODES"),
		ChainId:          getEnvUint64("MILON_CHAIN_ID", 0),
		EnableBodyLog:    getEnvBool("ENABLE_BODY_LOG", false),
	}
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

// getEnvList reads a comma-separated environment variable into a slice.
// Empty entries are dropped; an unset or blank variable yields nil.
func getEnvList(key string) []string {
	raw, exists := os.LookupEnv(key)
	if !exists {
		return nil
	}

	parts := strings.Split(raw, ",")
	list := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			list = append(list, part)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return list
}

func getEnvBool(key string, defaultValue bool) bool {
	if value, exists := os.LookupEnv(key); exists {
		b, err := strconv.ParseBool(value)
		if err != nil {
			return defaultValue
		}
		return b
	}
	return defaultValue
}

func getEnvUint64(key string, defaultValue uint64) uint64 {
	if value, exists := os.LookupEnv(key); exists {
		v, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return defaultValue
		}
		return v
	}
	return defaultValue
}
