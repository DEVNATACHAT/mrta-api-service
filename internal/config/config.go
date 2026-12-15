package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds all validated runtime configuration for mrta-api-service.
type Config struct {
	AppEnv            string
	AppVersion        string
	HTTPAddr          string
	CORSOrigins       []string
	DataSource        string // "demo" | "prod"
	DemoDataDir       string
	DataDictionaryCSV string

	AuthMode                string // "dev" | "keycloak"
	KeycloakIssuer          string
	KeycloakAudience        string
	KeycloakAdminURL        string
	KeycloakRealm           string
	KeycloakAdminClientID   string
	KeycloakAdminClientSec  string

	DBURL    string
	RedisURL string

	OpenMetadataURL   string
	OpenMetadataToken string

	TrinoURL     string
	TrinoCatalog string
	TrinoSchema  string

	SupersetURL          string
	SupersetUser         string
	SupersetPassword     string
	SupersetPublicDomain string

	OllamaBaseURL    string
	OllamaAPIKey     string
	OllamaChatModel  string
	OllamaEmbedURL   string
	OllamaEmbedModel string
	LLMExternal      bool

	VectorDBURL      string
	VectorCollection string

	MinIOEndpoint  string
	MinIOAccessKey string
	MinIOSecretKey string
	MinIOBucket    string
	MinIOUseSSL    bool
	AirflowURL     string
	AIAgentURL     string

	UseRealLLM    bool
	UseRealVector bool

	RateLimitPerMinute int
	AIDailyQuestionCap int
}

// Load reads environment variables (and optional .env file) and validates safety invariants.
func Load() (*Config, error) {
	_ = godotenv.Load()

	cfg := &Config{
		AppEnv:            getEnv("APP_ENV", "dev"),
		AppVersion:        getEnv("APP_VERSION", "0.1.0"),
		HTTPAddr:          getEnv("HTTP_ADDR", ":8080"),
		CORSOrigins:       splitCSV(getEnv("CORS_ORIGINS", "http://127.0.0.1:5175,http://localhost:5175,http://localhost:5173,http://127.0.0.1:5173")),
		DataSource:        strings.ToLower(getEnv("DATA_SOURCE", "demo")),
		DemoDataDir:       getEnv("DEMO_DATA_DIR", "./demo-data"),
		DataDictionaryCSV: getEnv("DATA_DICTIONARY_CSV", "./docs/data-dictionary-columns.csv"),

		AuthMode:               strings.ToLower(getEnv("AUTH_MODE", "dev")),
		KeycloakIssuer:         getEnv("KEYCLOAK_ISSUER", "http://localhost:8081/realms/mrta-dev"),
		KeycloakAudience:       getEnv("KEYCLOAK_AUDIENCE", "mrta-api"),
		KeycloakAdminURL:       getEnv("KEYCLOAK_ADMIN_URL", "http://localhost:8081"),
		KeycloakRealm:          getEnv("KEYCLOAK_REALM", "mrta-dev"),
		KeycloakAdminClientID:  getEnv("KEYCLOAK_ADMIN_CLIENT_ID", "mrta-api-admin"),
		KeycloakAdminClientSec: getEnv("KEYCLOAK_ADMIN_CLIENT_SECRET", ""),

		DBURL:    getEnv("DB_URL", ""),
		RedisURL: getEnv("REDIS_URL", ""),

		OpenMetadataURL:   getEnv("OPENMETADATA_URL", ""),
		OpenMetadataToken: getEnv("OPENMETADATA_TOKEN", ""),

		TrinoURL:     getEnv("TRINO_URL", ""),
		TrinoCatalog: getEnv("TRINO_CATALOG", "lake"),
		TrinoSchema:  getEnv("TRINO_SCHEMA", "gold"),

		SupersetURL:          getEnv("SUPERSET_URL", ""),
		SupersetUser:         getEnv("SUPERSET_USER", "admin"),
		SupersetPassword:     getEnv("SUPERSET_PASSWORD", ""),
		SupersetPublicDomain: getEnv("SUPERSET_PUBLIC_DOMAIN", "http://localhost:8088"),

		OllamaBaseURL:    getEnv("OLLAMA_BASE_URL", ""),
		OllamaAPIKey:     getEnv("OLLAMA_API_KEY", ""),
		OllamaChatModel:  getEnv("OLLAMA_CHAT_MODEL", "gpt-oss:20b"),
		OllamaEmbedURL:   getEnv("OLLAMA_EMBED_URL", ""),
		OllamaEmbedModel: getEnv("OLLAMA_EMBED_MODEL", "bge-m3"),
		LLMExternal:      getBool("LLM_EXTERNAL", false),

		VectorDBURL:      getEnv("VECTOR_DB_URL", ""),
		VectorCollection: getEnv("VECTOR_COLLECTION", "mrta_knowledge"),

		MinIOEndpoint:  getEnv("MINIO_ENDPOINT", ""),
		MinIOAccessKey: getEnv("MINIO_ACCESS_KEY", "minioadmin"),
		MinIOSecretKey: getEnv("MINIO_SECRET_KEY", "minioadmin"),
		MinIOBucket:    getEnv("MINIO_BUCKET", "mrta-lake"),
		MinIOUseSSL:    getBool("MINIO_USE_SSL", false),
		AirflowURL:     getEnv("AIRFLOW_URL", ""),
		AIAgentURL:     getEnv("AI_AGENT_URL", ""),

		UseRealLLM:    getBool("USE_REAL_LLM", false),
		UseRealVector: getBool("USE_REAL_VECTOR", false),

		RateLimitPerMinute: getInt("RATE_LIMIT_PER_MINUTE", 120),
		AIDailyQuestionCap: getInt("AI_DAILY_QUESTION_CAP", 50),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate enforces critical security & environment invariants (including Decision 15 Dec: no external LLM in prod).
func (c *Config) Validate() error {
	if c.DataSource != "demo" && c.DataSource != "prod" {
		return fmt.Errorf("DATA_SOURCE must be 'demo' or 'prod', got %q", c.DataSource)
	}
	if c.AuthMode != "dev" && c.AuthMode != "keycloak" {
		return fmt.Errorf("AUTH_MODE must be 'dev' or 'keycloak', got %q", c.AuthMode)
	}

	if c.AppEnv == "prod" || c.AppEnv == "production" {
		if c.AuthMode != "keycloak" {
			return fmt.Errorf("AUTH_MODE must be 'keycloak' when APP_ENV=%s", c.AppEnv)
		}
		if c.DBURL == "" {
			return fmt.Errorf("DB_URL is required in production")
		}
		if c.LLMExternal {
			return fmt.Errorf("LLM_EXTERNAL=true is forbidden in production (MRTA policy: real data must use on-prem Ollama)")
		}
		if c.OllamaBaseURL != "" && isExternalURL(c.OllamaBaseURL) {
			return fmt.Errorf("OLLAMA_BASE_URL=%q points outside organization network; forbidden in production", c.OllamaBaseURL)
		}
	}
	return nil
}

func isExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || host == "127.0.0.1" || host == "ollama" {
		return false
	}
	if strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".mrta.co.th") || strings.HasSuffix(host, ".mrta.go.th") {
		return false
	}
	if strings.HasPrefix(host, "10.") || strings.HasPrefix(host, "192.168.") || strings.HasPrefix(host, "172.") {
		return false
	}
	return true
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getBool(key string, fallback bool) bool {
	v := strings.ToLower(getEnv(key, ""))
	if v == "" {
		return fallback
	}
	return v == "true" || v == "1" || v == "yes"
}

func getInt(key string, fallback int) int {
	v := getEnv(key, "")
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func splitCSV(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
