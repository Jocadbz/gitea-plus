package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Gitea struct {
		BaseURL   string `toml:"base_url"`
		CustomDir string `toml:"custom_dir"`
	} `toml:"gitea"`
	Attribution []struct {
		Login   string   `toml:"login"`
		Emails  []string `toml:"emails"`
		Aliases []string `toml:"aliases"`
	} `toml:"attribution"`
}

func Load(path string) (Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if err != nil {
		return c, fmt.Errorf("read config: %w", err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return c, fmt.Errorf("unknown configuration keys: %v", keys)
	}
	u, err := url.Parse(c.Gitea.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return c, fmt.Errorf("gitea.base_url must be an HTTP(S) origin without a path")
	}
	c.Gitea.BaseURL = strings.TrimSuffix(c.Gitea.BaseURL, "/")
	if !filepath.IsAbs(c.Gitea.CustomDir) || filepath.Clean(c.Gitea.CustomDir) == "/" {
		return c, fmt.Errorf("gitea.custom_dir must be an absolute directory path")
	}
	if info, err := os.Stat(c.Gitea.CustomDir); err != nil || !info.IsDir() {
		return c, fmt.Errorf("gitea.custom_dir must be an existing directory")
	}
	seen := make(map[string]bool)
	for _, a := range c.Attribution {
		name := strings.ToLower(strings.TrimSpace(a.Login))
		if name == "" || name != strings.ToLower(a.Login) || strings.ContainsAny(name, "/\\\x00") || seen[name] {
			return c, fmt.Errorf("invalid or duplicated attribution login")
		}
		seen[name] = true
	}
	return c, nil
}
