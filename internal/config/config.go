package config

import (
	"fmt"
	"github.com/BurntSushi/toml"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Gitea struct {
		BaseURL             string   `toml:"base_url"`
		CustomDir           string   `toml:"custom_dir"`
		RepositoryRoot      string   `toml:"repository_root"`
		ExcludeRepositories []string `toml:"exclude_repositories"`
	} `toml:"gitea"`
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
	if c.Gitea.RepositoryRoot == "" {
		c.Gitea.RepositoryRoot = filepath.Join(filepath.Dir(c.Gitea.CustomDir), "repositories")
	}
	if !filepath.IsAbs(c.Gitea.RepositoryRoot) || filepath.Clean(c.Gitea.RepositoryRoot) == "/" {
		return c, fmt.Errorf("gitea.repository_root must be an absolute repository directory")
	}
	for _, name := range c.Gitea.ExcludeRepositories {
		p := strings.Split(name, "/")
		if len(p) != 2 || p[0] == "" || p[1] == "" {
			return c, fmt.Errorf("exclusions must be owner/repository")
		}
	}
	return c, nil
}
