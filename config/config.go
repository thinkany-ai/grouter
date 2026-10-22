package config

import (
	"os"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Server   ServerConfig   `toml:"server"`
	Database DatabaseConfig `toml:"database"`
	Admin    AdminConfig    `toml:"admin"`
	Security SecurityConfig `toml:"security"`
}

type ServerConfig struct {
	Host       string `toml:"host"`
	Port       int    `toml:"port"`
	PublicURL  string `toml:"public_url"`
	APIBaseURL string `toml:"api_base_url"`
}

type DatabaseConfig struct {
	DSN string `toml:"dsn"`
}

type AdminConfig struct {
	Username string `toml:"username"`
	Key      string `toml:"key"`
	Token    string `toml:"token"`
}

type SecurityConfig struct {
	EncryptionKey string `toml:"encryption_key"`
}

var C Config

func Load(path string) error {
	if path == "" {
		path = "env.toml"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := toml.Unmarshal(data, &C); err != nil {
		return err
	}
	if token, ok := os.LookupEnv("GROUTER_ADMIN_TOKEN"); ok {
		C.Admin.Token = token
	}
	return nil
}
