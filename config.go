package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	APIKey     string
	BaseURL    string
	FastModel  string
	SmartModel string
	ProxyURL   string
}

func LoadConfig(path string) (Config, error) {
	cfg := Config{
		BaseURL:    "https://api.deepseek.com",
		FastModel:  "deepseek-chat",
		SmartModel: "deepseek-reasoner",
	}
	_ = loadDotEnv(path)
	cfg.APIKey = os.Getenv("DEEPSEEK_API_KEY")
	if v := os.Getenv("DEEPSEEK_BASE_URL"); v != "" {
		cfg.BaseURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("DEEPSEEK_API_MODEL_FAST"); v != "" {
		cfg.FastModel = v
	}
	if v := os.Getenv("DEEPSEEK_API_MODEL_SMART"); v != "" {
		cfg.SmartModel = v
	}
	cfg.ProxyURL = firstNonEmpty(
		os.Getenv("DEEPSEEK_PROXY_URL"),
		os.Getenv("HTTPS_PROXY"),
		os.Getenv("HTTP_PROXY"),
		os.Getenv("ALL_PROXY"),
		"http://127.0.0.1:7890",
	)
	if cfg.APIKey == "" {
		return cfg, fmt.Errorf("DEEPSEEK_API_KEY is empty; fill .env or environment")
	}
	return cfg, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func loadDotEnv(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
	return scanner.Err()
}
